// Copyright (c) Red Hat, Inc.
// SPDX-License-Identifier: MPL-2.0

package cloud

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/hashicorp/packer-plugin-sdk/multistep"
	"github.com/hashicorp/packer-plugin-sdk/packer"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

type StepCreateCloudInit struct {
	Config *Config
	Client kubernetes.Interface
}

func (s *StepCreateCloudInit) Run(ctx context.Context, state multistep.StateBag) multistep.StepAction {
	ui := state.Get("ui").(packer.Ui)
	name := s.Config.GetName()
	namespace := s.Config.GetNamespace()
	userData := s.Config.GetCloudInitUserData()
	networkData := s.Config.GetCloudInitNetworkData()

	ui.Sayf("Creating cloud-init Secret for VM (%s/%s)...", namespace, name+"-cloudinit")

	// Process user data with auto-cleanup if enabled
	processedUserData := userData
	if s.Config.GetAutoCleanupCloudInit() {
		ui.Say("Adding golden image cleanup to cloud-init user data...")
		processedUserData = s.addGoldenImageCleanup(userData)
	}

	// Create secret data
	secretData := map[string]string{
		"userdata": processedUserData,
	}

	// Add network data if provided
	if networkData != "" {
		secretData["networkdata"] = networkData
	}

	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name: name + "-cloudinit",
			Labels: map[string]string{
				"app.kubernetes.io/name":      "packer-builder",
				"app.kubernetes.io/component": "cloud-init",
			},
		},
		StringData: secretData,
	}

	_, err := s.Client.CoreV1().Secrets(namespace).Create(ctx, secret, metav1.CreateOptions{})
	if err != nil {
		ui.Error(fmt.Sprintf("Failed to create cloud-init Secret: %v", err))
		return multistep.ActionHalt
	}

	ui.Say("Cloud-init Secret created successfully")

	return multistep.ActionContinue
}

func (s *StepCreateCloudInit) Cleanup(state multistep.StateBag) {
	ui := state.Get("ui").(packer.Ui)
	name := s.Config.GetName()
	namespace := s.Config.GetNamespace()

	ui.Sayf("Cleaning up cloud-init Secret (%s/%s)...", namespace, name+"-cloudinit")

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	_ = s.Client.CoreV1().Secrets(namespace).Delete(ctx, name+"-cloudinit", metav1.DeleteOptions{})
}

// addGoldenImageCleanup adds cleanup commands to user data for golden image creation
func (s *StepCreateCloudInit) addGoldenImageCleanup(userData string) string {
	cleanupScript := `
# Golden Image Cleanup Commands
# These commands run after all user configuration to prepare the image for reuse
runcmd:
  - echo "Starting golden image cleanup..."

  # Clean cloud-init state completely
  - cloud-init clean --logs
  - rm -rf /var/lib/cloud/instances/*
  - rm -rf /var/log/cloud-init*
  - rm -rf /run/cloud-init*
  - rm -f /etc/cloud/cloud.cfg.d/99*.cfg

  # Package cleanup
  - apt-get autoremove -y || echo "Package cleanup failed, continuing..."
  - apt-get autoclean || echo "Package cache cleanup failed, continuing..."

  # Temporary file cleanup
  - rm -rf /tmp/* /var/tmp/* /var/crash/* 2>/dev/null || true

  # Shell history cleanup
  - rm -f ~/.bash_history ~/.zsh_history ~/.history 2>/dev/null || true
  - history -c 2>/dev/null || true

  # Log cleanup (keep essential logs)
  - find /var/log -type f -name "*.log" -exec truncate -s 0 {} \; 2>/dev/null || true
  - journalctl --vacuum-time=1d 2>/dev/null || true

  # Filesystem optimization
  - sync
  - fstrim -av 2>/dev/null || echo "fstrim not supported, continuing..."

  - echo "Golden image cleanup completed successfully!"
`

	// Check if user data already has runcmd section
	if strings.Contains(userData, "runcmd:") {
		// Append to existing runcmd
		userData = appendToRuncmd(userData, cleanupScript)
	} else {
		// Add new runcmd section
		userData = userData + cleanupScript
	}

	return userData
}

// appendToRuncmd appends commands to existing runcmd section
func appendToRuncmd(userData, additionalCommands string) string {
	lines := strings.Split(userData, "\n")
	result := make([]string, 0, len(lines)+10)
	inRuncmd := false
	runcmdIndent := ""

	for _, line := range lines {
		result = append(result, line)

		trimmed := strings.TrimSpace(line)
		if trimmed == "runcmd:" {
			inRuncmd = true
			runcmdIndent = line[:len(line)-len("runcmd:")]
		} else if inRuncmd {
			// Check if we're still in runcmd section
			if trimmed != "" && !strings.HasPrefix(line, runcmdIndent) && !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "\t") {
				// We've exited runcmd, add additional commands before continuing
				additionalLines := strings.Split(additionalCommands, "\n")
				for _, cmdLine := range additionalLines {
					cmdLine = strings.TrimSpace(cmdLine)
					if cmdLine != "" && !strings.HasPrefix(cmdLine, "#") {
						// Add proper indentation
						result = append(result, runcmdIndent+"  "+cmdLine)
					}
				}
				inRuncmd = false
			}
		}
	}

	// If we never exited runcmd (file ends with runcmd), append cleanup
	if inRuncmd {
		additionalLines := strings.Split(additionalCommands, "\n")
		for _, cmdLine := range additionalLines {
			cmdLine = strings.TrimSpace(cmdLine)
			if cmdLine != "" && !strings.HasPrefix(cmdLine, "#") {
				result = append(result, runcmdIndent+"  "+cmdLine)
			}
		}
	}

	return strings.Join(result, "\n")
}
