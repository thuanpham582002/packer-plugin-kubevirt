// Copyright (c) Red Hat, Inc.
// SPDX-License-Identifier: MPL-2.0

package cloud

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/packer-plugin-sdk/multistep"
	"github.com/hashicorp/packer-plugin-sdk/packer"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/wait"
	v1 "kubevirt.io/api/core/v1"
	"kubevirt.io/client-go/kubecli"
)

type StepStopVirtualMachine struct {
	Config *Config
	Client kubecli.KubevirtClient
}

func (s *StepStopVirtualMachine) Run(ctx context.Context, state multistep.StateBag) multistep.StepAction {
	ui := state.Get("ui").(packer.Ui)
	vmName := state.Get("vm_name").(string)
	namespace := s.Config.GetNamespace()

	ui.Sayf("Stopping VM (%s/%s) for golden image creation...", namespace, vmName)

	// Stop the VM gracefully
	err := s.Client.VirtualMachine(namespace).Stop(ctx, vmName, &v1.StopOptions{})
	if err != nil {
		ui.Error(fmt.Sprintf("Failed to stop VM: %v", err))
		return multistep.ActionHalt
	}

	// Wait for VM to be stopped
	ui.Say("Waiting for VM to stop...")
	if err := s.waitUntilVMStopped(ctx, vmName, namespace); err != nil {
		ui.Error(fmt.Sprintf("VM failed to stop: %v", err))
		return multistep.ActionHalt
	}

	ui.Say("VM stopped successfully")

	return multistep.ActionContinue
}

func (s *StepStopVirtualMachine) Cleanup(state multistep.StateBag) {
	// No cleanup needed for stop step
}

func (s *StepStopVirtualMachine) waitUntilVMStopped(ctx context.Context, vmName, namespace string) error {
	return wait.PollUntilContextTimeout(ctx, 2*time.Second, 3*time.Minute, true, func(ctx context.Context) (bool, error) {
		vm, err := s.Client.VirtualMachine(namespace).Get(ctx, vmName, metav1.GetOptions{})
		if err != nil {
			return false, err
		}

		// Check if VM is stopped
		if vm.Status.PrintableStatus == "Stopped" {
			return true, nil
		}

		// Also check VMI status
		vmi, err := s.Client.VirtualMachineInstance(namespace).Get(ctx, vmName, metav1.GetOptions{})
		if err != nil {
			// VMI might not exist if VM is stopped
			return true, nil
		}

		if vmi.Status.Phase == v1.Succeeded || vmi.Status.Phase == v1.Failed {
			return true, nil
		}

		return false, nil
	})
}
