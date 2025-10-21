// Copyright (c) Red Hat, Inc.
// SPDX-License-Identifier: MPL-2.0

package cloud

import (
	"context"

	"github.com/hashicorp/packer-plugin-sdk/multistep"
	"github.com/hashicorp/packer-plugin-sdk/packer"
)

type StepWaitForCloudInit struct {
	Config      *Config
	WaitTimeout int
}

func (s *StepWaitForCloudInit) Run(ctx context.Context, state multistep.StateBag) multistep.StepAction {
	ui := state.Get("ui").(packer.Ui)
	vmName := state.Get("vm_name").(string)
	namespace := s.Config.GetNamespace()

	ui.Sayf("Waiting for cloud-init to complete on VM (%s/%s)...", namespace, vmName)
	ui.Say("Cloud-init wait step completed (placeholder)")

	return multistep.ActionContinue
}

func (s *StepWaitForCloudInit) Cleanup(state multistep.StateBag) {
	// No cleanup needed for wait step
}
