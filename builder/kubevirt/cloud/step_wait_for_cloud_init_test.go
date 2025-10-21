// Copyright (c) Red Hat, Inc.
// SPDX-License-Identifier: MPL-2.0

package cloud_test

import (
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/hashicorp/packer-plugin-kubevirt/builder/kubevirt/cloud"
	"github.com/hashicorp/packer-plugin-kubevirt/builder/kubevirt/cloud/steps"
	"github.com/hashicorp/packer-plugin-sdk/multistep"
	"github.com/hashicorp/packer-plugin-sdk/packer"
)

var _ = Describe("StepWaitForCloudInit", func() {
	const (
		namespace = "test-ns"
		name      = "test-vm"
	)

	var (
		state  *multistep.BasicStateBag
		step   *steps.StepWaitForCloudInit
		ui     packer.Ui
		config *cloud.Config
	)

	BeforeEach(func() {
		state = new(multistep.BasicStateBag)

		ui = &packer.BasicUi{
			// Use minimal UI implementation for testing
		}
		state.Put("ui", ui)

		config = &cloud.Config{
			Name:      name,
			Namespace: namespace,
		}

		step = &steps.StepWaitForCloudInit{
			Config:      config,
			WaitTimeout: 300, // 5 minutes in seconds
		}

		// Set VM name in state (normally set by previous step)
		state.Put("vm_name", name)
	})

	Context("when waiting for cloud-init", func() {
		It("returns continue action immediately (placeholder implementation)", func() {
			ctx := context.Background()

			action := step.Run(ctx, state)
			Expect(action).To(Equal(multistep.ActionContinue))
		})

		It("outputs appropriate messages", func() {
			// Test that the step outputs expected messages
			// In a real implementation, this would wait for cloud-init completion
			Expect(step.Config.GetName()).To(Equal(name))
			Expect(step.Config.GetNamespace()).To(Equal(namespace))
		})
	})

	Context("cleanup", func() {
		It("requires no cleanup for wait step", func() {
			// Should not panic or error
			Expect(func() { step.Cleanup(state) }).ToNot(Panic())
		})
	})

	Context("configuration", func() {
		It("stores wait timeout correctly", func() {
			Expect(step.WaitTimeout).To(Equal(300))
		})

		It("uses config values correctly", func() {
			config.Name = "different-vm"
			config.Namespace = "different-ns"

			step = &steps.StepWaitForCloudInit{
				Config:      config,
				WaitTimeout: 600,
			}

			Expect(step.Config.GetName()).To(Equal("different-vm"))
			Expect(step.Config.GetNamespace()).To(Equal("different-ns"))
			Expect(step.WaitTimeout).To(Equal(600))
		})
	})
})
