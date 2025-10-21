// Copyright (c) Red Hat, Inc.
// SPDX-License-Identifier: MPL-2.0

package cloud

import (
	"context"
	"fmt"

	"github.com/hashicorp/packer-plugin-sdk/multistep"
	"github.com/hashicorp/packer-plugin-sdk/packer"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"kubevirt.io/client-go/kubecli"
	cdiv1 "kubevirt.io/containerized-data-importer-api/pkg/apis/core/v1beta1"
)

type StepValidateCloudImage struct {
	Config *Config
	Client kubecli.KubevirtClient
}

func (s *StepValidateCloudImage) Run(ctx context.Context, state multistep.StateBag) multistep.StepAction {
	ui := state.Get("ui").(packer.Ui)
	name := s.Config.GetCloudImageVolumeName()
	namespace := s.Config.GetNamespace()

	ui.Sayf("Validating cloud image DataVolume (%s/%s)...", namespace, name)

	// Get the DataVolume
	dv, err := s.Client.CdiClient().CdiV1beta1().DataVolumes(namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		ui.Error(fmt.Sprintf("Failed to get DataVolume %s/%s: %v", namespace, name, err))
		return multistep.ActionHalt
	}

	// Check DataVolume status
	if dv.Status.Phase != cdiv1.Succeeded {
		ui.Error(fmt.Sprintf("DataVolume %s/%s is not ready. Current phase: %s", namespace, name, dv.Status.Phase))
		return multistep.ActionHalt
	}

	// Validate source type - should be suitable for cloud boot
	sourceType := "unknown"
	if dv.Spec.Source != nil {
		if dv.Spec.Source.Registry != nil {
			sourceType = "containerdisk"
		} else if dv.Spec.Source.HTTP != nil {
			sourceType = "http"
			// Check if it's a cloud image (not ISO)
			if url := dv.Spec.Source.HTTP.URL; url != "" {
				if isImageURL(url) {
					sourceType = "cloud-image"
				} else if isISOURL(url) {
					sourceType = "iso" // Not suitable for cloud builder
				}
			}
		}
	}

	if sourceType == "iso" {
		ui.Error(fmt.Sprintf("DataVolume %s/%s contains an ISO image, not a cloud image. Use kubevirt-iso builder instead.", namespace, name))
		return multistep.ActionHalt
	}

	if sourceType == "unknown" {
		ui.Sayf("Warning: Unknown source type for DataVolume %s/%s. Proceeding anyway...", namespace, name)
	}

	ui.Sayf("Cloud image DataVolume validated successfully (type: %s)", sourceType)

	// Store DataVolume info for later steps
	state.Put("cloud_image_dv", dv)
	state.Put("cloud_image_source_type", sourceType)

	return multistep.ActionContinue
}

func (s *StepValidateCloudImage) Cleanup(state multistep.StateBag) {
	// No cleanup needed for validation step
}

// isImageURL checks if URL points to a cloud image file
func isImageURL(url string) bool {
	imageExts := []string{".img", ".qcow2", ".raw", ".vhd", ".vmdk"}
	for _, ext := range imageExts {
		if contains(url, ext) {
			return true
		}
	}
	return false
}

// isISOURL checks if URL points to an ISO file
func isISOURL(url string) bool {
	return contains(url, ".iso")
}

// contains checks if string contains substring
func contains(s, substr string) bool {
	return len(s) >= len(substr) && s[len(s)-len(substr):] == substr
}
