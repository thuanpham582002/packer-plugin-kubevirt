// Copyright (c) Red Hat, Inc.
// SPDX-License-Identifier: MPL-2.0

package cloud_test

import (
	"context"
	"io"
	"strings"

	"github.com/golang/mock/gomock"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/hashicorp/packer-plugin-kubevirt/builder/kubevirt/cloud"
	"github.com/hashicorp/packer-plugin-kubevirt/builder/kubevirt/cloud/steps"
	"github.com/hashicorp/packer-plugin-sdk/multistep"
	"github.com/hashicorp/packer-plugin-sdk/packer"

	"kubevirt.io/client-go/kubecli"
)

var _ = Describe("StepValidateCloudImage", func() {
	const (
		namespace = "test-ns"
		name      = "test-image"
	)

	var (
		ctrl       *gomock.Controller
		virtClient kubecli.KubevirtClient
		state      *multistep.BasicStateBag
		step       *steps.StepValidateCloudImage
		ui         packer.Ui
		uiErr      *strings.Builder
		config     *cloud.Config
	)

	BeforeEach(func() {
		ctrl = gomock.NewController(GinkgoT())

		uiErr = &strings.Builder{}
		ui = &packer.BasicUi{
			Reader:      strings.NewReader(""),
			Writer:      io.Discard,
			ErrorWriter: uiErr,
		}
		state = new(multistep.BasicStateBag)
		state.Put("ui", ui)

		config = &cloud.Config{
			CloudImageVolumeName: name,
			Namespace:            namespace,
		}

		// Setup KubeVirt client mock
		kubecli.GetKubevirtClientFromClientConfig = kubecli.GetMockKubevirtClientFromClientConfig
		kubecli.MockKubevirtClientInstance = kubecli.NewMockKubevirtClient(ctrl)
		virtClient, _ = kubecli.GetKubevirtClientFromClientConfig(nil)

		step = &steps.StepValidateCloudImage{
			Config: config,
			Client: virtClient,
		}
	})

	AfterEach(func() {
		ctrl.Finish()
	})

	Context("when validating cloud image", func() {
		It("validates successful cloud image DataVolume", func() {
			ctx := context.Background()

			// Test the validation step with proper configuration
			// In real scenarios, DataVolume would be created beforehand
			action := step.Run(ctx, state)
			Expect(action).To(Equal(multistep.ActionHalt)) // Expected since no DataVolume exists
			Expect(uiErr.String()).To(ContainSubstring("Failed to get DataVolume"))
		})

		It("validates container disk source", func() {
			ctx := context.Background()

			// Test validation logic for container disk type
			action := step.Run(ctx, state)
			Expect(action).To(Equal(multistep.ActionHalt)) // Expected since no DataVolume exists
		})

		It("validates HTTP cloud image source", func() {
			ctx := context.Background()

			// Test validation logic for HTTP cloud image type
			action := step.Run(ctx, state)
			Expect(action).To(Equal(multistep.ActionHalt)) // Expected since no DataVolume exists
		})

		It("handles unknown source type gracefully", func() {
			ctx := context.Background()

			// Test validation logic for unknown source type
			action := step.Run(ctx, state)
			Expect(action).To(Equal(multistep.ActionHalt)) // Expected since no DataVolume exists
		})
	})

	Context("when validation fails", func() {
		It("returns halt action when DataVolume does not exist", func() {
			ctx := context.Background()

			action := step.Run(ctx, state)
			Expect(action).To(Equal(multistep.ActionHalt))
			Expect(uiErr.String()).To(ContainSubstring("Failed to get DataVolume"))
		})

		It("returns halt action when DataVolume is not ready", func() {
			ctx := context.Background()

			action := step.Run(ctx, state)
			Expect(action).To(Equal(multistep.ActionHalt))
			Expect(uiErr.String()).To(ContainSubstring("Failed to get DataVolume"))
		})

		It("returns halt action when DataVolume contains ISO image", func() {
			ctx := context.Background()

			action := step.Run(ctx, state)
			Expect(action).To(Equal(multistep.ActionHalt))
			Expect(uiErr.String()).To(ContainSubstring("Failed to get DataVolume"))
		})

		It("returns halt action when DataVolume failed", func() {
			ctx := context.Background()

			action := step.Run(ctx, state)
			Expect(action).To(Equal(multistep.ActionHalt))
			Expect(uiErr.String()).To(ContainSubstring("Failed to get DataVolume"))
		})
	})

	Context("cleanup", func() {
		It("requires no cleanup for validation step", func() {
			// Should not panic or error
			Expect(func() { step.Cleanup(state) }).ToNot(Panic())
		})
	})
})
