// Copyright (c) Red Hat, Inc.
// SPDX-License-Identifier: MPL-2.0

package cloud_test

import (
	"context"
	"io"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/hashicorp/packer-plugin-kubevirt/builder/kubevirt/cloud"
	"github.com/hashicorp/packer-plugin-kubevirt/builder/kubevirt/cloud/steps"
	"github.com/hashicorp/packer-plugin-sdk/multistep"
	"github.com/hashicorp/packer-plugin-sdk/packer"
)

var _ = Describe("StepWaitForInstallation", func() {
	var (
		state *multistep.BasicStateBag
		step  *steps.StepWaitForInstallation
	)

	BeforeEach(func() {
		errorBuffer := &strings.Builder{}
		ui := &packer.BasicUi{
			Reader:      strings.NewReader(""),
			Writer:      io.Discard,
			ErrorWriter: errorBuffer,
		}
		state = new(multistep.BasicStateBag)
		state.Put("ui", ui)
	})

	Context("Run", func() {
		It("waits for the specified duration and continues", func() {
			step = &steps.StepWaitForInstallation{
				Config: &cloud.Config{InstallationWaitTimeout: 2 * time.Second},
			}

			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			action := step.Run(ctx, state)
			Expect(action).To(Equal(multistep.ActionContinue))
		})

		It("continues immediately when no wait time specified", func() {
			step = &steps.StepWaitForInstallation{
				Config: &cloud.Config{InstallationWaitTimeout: 0},
			}

			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			action := step.Run(ctx, state)
			Expect(action).To(Equal(multistep.ActionContinue))
		})

		It("halts when context is cancelled before wait time elapses", func() {
			step = &steps.StepWaitForInstallation{
				Config: &cloud.Config{InstallationWaitTimeout: 5 * time.Second},
			}

			ctx, cancel := context.WithCancel(context.Background())
			go func() {
				time.Sleep(1 * time.Second)
				cancel()
			}()

			action := step.Run(ctx, state)
			Expect(action).To(Equal(multistep.ActionHalt))
		})
	})
})
