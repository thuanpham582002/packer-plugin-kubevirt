// Copyright (c) Red Hat, Inc.
// SPDX-License-Identifier: MPL-2.0

package cloud

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/packer-plugin-sdk/multistep"
	"github.com/hashicorp/packer-plugin-sdk/packer"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/wait"

	"kubevirt.io/client-go/kubecli"
	cdiv1 "kubevirt.io/containerized-data-importer-api/pkg/apis/core/v1beta1"
)

type StepCreateGoldenImage struct {
	Config *Config
	Client kubecli.KubevirtClient
}

func (s *StepCreateGoldenImage) Run(ctx context.Context, state multistep.StateBag) multistep.StepAction {
	ui := state.Get("ui").(packer.Ui)
	vmName := state.Get("vm_name").(string)
	namespace := s.getConfigNamespace()

	// Determine golden image name
	goldenImageName := s.getGoldenImageName(vmName)

	ui.Sayf("Creating golden image DataVolume (%s/%s) from VM...", namespace, goldenImageName)

	// Get the VM to find the source PVC
	_, err := s.Client.VirtualMachine(namespace).Get(ctx, vmName, metav1.GetOptions{})
	if err != nil {
		ui.Error(fmt.Sprintf("Failed to get VM: %v", err))
		return multistep.ActionHalt
	}

	// Find the root disk PVC
	sourcePVCName, err := s.findRootDiskPVC(ctx, vmName, namespace)
	if err != nil {
		ui.Error(fmt.Sprintf("Failed to find root disk PVC: %v", err))
		return multistep.ActionHalt
	}

	// Create the golden image DataVolume
	goldenDataVolume := s.createGoldenImageDataVolume(goldenImageName, sourcePVCName)

	_, err = s.Client.CdiClient().CdiV1beta1().DataVolumes(namespace).Create(ctx, goldenDataVolume, metav1.CreateOptions{})
	if err != nil {
		ui.Error(fmt.Sprintf("Failed to create golden image DataVolume: %v", err))
		return multistep.ActionHalt
	}

	ui.Sayf("Waiting for golden image DataVolume to become ready...")

	// Wait for the golden image to be created
	if err := s.waitUntilGoldenImageReady(ctx, goldenImageName, namespace); err != nil {
		ui.Error(fmt.Sprintf("Golden image creation failed: %v", err))
		return multistep.ActionHalt
	}

	ui.Sayf("Golden image created successfully: %s/%s", namespace, goldenImageName)

	// Store golden image name for artifact
	state.Put("golden_image_name", goldenImageName)
	state.Put("golden_image_namespace", namespace)

	return multistep.ActionContinue
}

func (s *StepCreateGoldenImage) Cleanup(state multistep.StateBag) {
	// No cleanup needed for golden image creation step
}

func (s *StepCreateGoldenImage) getGoldenImageName(vmName string) string {
	goldenImageName := s.Config.GetGoldenImageName()
	if goldenImageName != "" {
		return goldenImageName
	}
	return vmName + "-golden"
}

func (s *StepCreateGoldenImage) findRootDiskPVC(ctx context.Context, vmName, namespace string) (string, error) {
	// Get the VMI to find PVC information
	vmi, err := s.Client.VirtualMachineInstance(namespace).Get(ctx, vmName, metav1.GetOptions{})
	if err != nil {
		return "", fmt.Errorf("failed to get VMI: %w", err)
	}

	// Look through volume status to find the root disk
	for _, volumeStatus := range vmi.Status.VolumeStatus {
		if volumeStatus.Name == "rootdisk" || volumeStatus.Name == "ubuntu-22-04-x86-64-iso" {
			if volumeStatus.PersistentVolumeClaimInfo != nil {
				return volumeStatus.PersistentVolumeClaimInfo.ClaimName, nil
			}
		}
	}

	return "", fmt.Errorf("root disk PVC not found")
}

func (s *StepCreateGoldenImage) createGoldenImageDataVolume(name, sourcePVCName string) *cdiv1.DataVolume {
	config := s.getConfig()

	diskSize := config.GetDiskSize()
	if diskSize == "" {
		diskSize = "20Gi"
	}

	return &cdiv1.DataVolume{
		ObjectMeta: metav1.ObjectMeta{
			Name: name,
			Labels: map[string]string{
				"app.kubernetes.io/name":      "packer-builder",
				"app.kubernetes.io/component": "golden-image",
				"golden-image":                "true",
			},
			Annotations: map[string]string{
				"packer-builder.io/source-vm":                      s.getVMName(),
				"packer-builder.io/build-time":                     time.Now().Format(time.RFC3339),
				"cdi.kubevirt.io/storage.bind.immediate.requested": "true",
			},
		},
		Spec: cdiv1.DataVolumeSpec{
			Source: &cdiv1.DataVolumeSource{
				PVC: &cdiv1.DataVolumeSourcePVC{
					Name:      sourcePVCName,
					Namespace: s.getConfigNamespace(),
				},
			},
			PVC: &corev1.PersistentVolumeClaimSpec{
				AccessModes: []corev1.PersistentVolumeAccessMode{
					corev1.ReadWriteOnce,
				},
				Resources: corev1.VolumeResourceRequirements{
					Requests: corev1.ResourceList{
						corev1.ResourceStorage: resource.MustParse(diskSize),
					},
				},
			},
		},
	}
}

func (s *StepCreateGoldenImage) waitUntilGoldenImageReady(ctx context.Context, name, namespace string) error {
	return wait.PollUntilContextTimeout(ctx, 5*time.Second, 10*time.Minute, true, func(ctx context.Context) (bool, error) {
		dv, err := s.Client.CdiClient().CdiV1beta1().DataVolumes(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return false, err
		}

		if dv.Status.Phase == cdiv1.Succeeded {
			return true, nil
		}

		if dv.Status.Phase == cdiv1.Failed {
			return false, fmt.Errorf("golden image DataVolume failed: %s", getDVFailureMessage(dv))
		}

		return false, nil
	})
}

func getDVFailureMessage(dv *cdiv1.DataVolume) string {
	for _, condition := range dv.Status.Conditions {
		if condition.Status == corev1.ConditionFalse && condition.Reason != "" {
			return fmt.Sprintf("%s: %s", condition.Reason, condition.Message)
		}
	}
	return "Unknown failure"
}

// Helper methods to extract config values
func (s *StepCreateGoldenImage) getConfig() *Config {
	return s.Config
}

func (s *StepCreateGoldenImage) getVMName() string {
	return s.Config.GetName()
}

func (s *StepCreateGoldenImage) getConfigNamespace() string {
	return s.Config.GetNamespace()
}
