// Copyright (c) Red Hat, Inc.
// SPDX-License-Identifier: MPL-2.0

package cloud

import (
	"context"
	"time"

	"github.com/hashicorp/packer-plugin-sdk/multistep"
	"github.com/hashicorp/packer-plugin-sdk/packer"
)

// StepWaitForInstallation waits for cloud-init installation to complete after VM creation.
type StepWaitForInstallation struct {
	Config *Config
}

// Run executes the wait step for installation.
func (s *StepWaitForInstallation) Run(ctx context.Context, state multistep.StateBag) multistep.StepAction {
	ui := state.Get("ui").(packer.Ui)
	installationWaitTimeout := s.Config.GetInstallationWaitTimeout()

	ui.Sayf("Starting installation wait step with timeout: %s", installationWaitTimeout.String())

	if int64(installationWaitTimeout) > 0 {
		ui.Sayf("Waiting %s to complete cloud-init installation...", installationWaitTimeout.String())

		select {
		case <-time.After(installationWaitTimeout):
			ui.Say("Installation wait completed successfully")
		case <-ctx.Done():
			ui.Say("Installation wait cancelled by context")
			return multistep.ActionHalt
		}
	} else {
		ui.Say("Installation wait timeout is 0, skipping wait step")
	}
	return multistep.ActionContinue
}

// Cleanup performs any necessary cleanup after the step.
func (s *StepWaitForInstallation) Cleanup(multistep.StateBag) {
	// No cleanup needed for wait step
}
