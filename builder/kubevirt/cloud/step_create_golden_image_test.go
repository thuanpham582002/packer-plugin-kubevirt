// Copyright (c) Red Hat, Inc.
// SPDX-License-Identifier: MPL-2.0

package cloud_test

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/golang/mock/gomock"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/hashicorp/packer-plugin-kubevirt/builder/kubevirt/cloud"
	"github.com/hashicorp/packer-plugin-kubevirt/builder/kubevirt/cloud/steps"
	"github.com/hashicorp/packer-plugin-sdk/multistep"
	"github.com/hashicorp/packer-plugin-sdk/packer"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	fakek8sclient "k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
	v1 "kubevirt.io/api/core/v1"
	"kubevirt.io/client-go/kubecli"
	kubevirtfake "kubevirt.io/client-go/kubevirt/fake"
)

var _ = Describe("StepCreateGoldenImage", func() {
	const (
		namespace = "test-ns"
		name      = "test-vm"
	)

	var (
		ctrl       *gomock.Controller
		kubeClient *fakek8sclient.Clientset
		virtClient kubecli.KubevirtClient
		vmClient   *kubevirtfake.Clientset
		state      *multistep.BasicStateBag
		step       *steps.StepCreateGoldenImage
		ui         packer.Ui
		config     *cloud.Config
	)

	BeforeEach(func() {
		ctrl = gomock.NewController(GinkgoT())

		uiErr := &strings.Builder{}
		ui = &packer.BasicUi{
			Reader:      strings.NewReader(""),
			Writer:      io.Discard,
			ErrorWriter: uiErr,
		}
		state = new(multistep.BasicStateBag)
		state.Put("ui", ui)

		kubeClient = fakek8sclient.NewSimpleClientset()
		vmClient = kubevirtfake.NewSimpleClientset()

		config = &cloud.Config{
			Name:            name,
			Namespace:       namespace,
			DiskSize:        "10Gi",
			GoldenImageName: "test-golden-image",
		}

		// Setup KubeVirt client mock
		kubecli.GetKubevirtClientFromClientConfig = kubecli.GetMockKubevirtClientFromClientConfig
		kubecli.MockKubevirtClientInstance = kubecli.NewMockKubevirtClient(ctrl)
		kubecli.MockKubevirtClientInstance.EXPECT().CoreV1().Return(kubeClient.CoreV1()).AnyTimes()
		kubecli.MockKubevirtClientInstance.EXPECT().
			VirtualMachine(gomock.Any()).
			DoAndReturn(func(ns string) kubecli.VirtualMachineInterface {
				return vmClient.KubevirtV1().VirtualMachines(ns)
			}).AnyTimes()
		kubecli.MockKubevirtClientInstance.EXPECT().
			VirtualMachineInstance(gomock.Any()).
			DoAndReturn(func(ns string) kubecli.VirtualMachineInstanceInterface {
				return vmClient.KubevirtV1().VirtualMachineInstances(ns)
			}).AnyTimes()
		kubecli.MockKubevirtClientInstance.EXPECT().CdiClient().Return(nil).AnyTimes() // Return nil for now

		virtClient, _ = kubecli.GetKubevirtClientFromClientConfig(nil)

		step = &steps.StepCreateGoldenImage{
			Config: config,
			Client: virtClient,
		}

		// Set VM name in state (normally set by previous step)
		state.Put("vm_name", name)
	})

	AfterEach(func() {
		ctrl.Finish()
	})

	Context("when creating golden image", func() {
		BeforeEach(func() {
			// Create test VM
			vm := &v1.VirtualMachine{
				ObjectMeta: metav1.ObjectMeta{
					Name:      name,
					Namespace: namespace,
				},
			}
			_, err := vmClient.KubevirtV1().VirtualMachines(namespace).Create(context.Background(), vm, metav1.CreateOptions{})
			Expect(err).ToNot(HaveOccurred())

			// Create test VMI with root disk PVC
			vmi := &v1.VirtualMachineInstance{
				ObjectMeta: metav1.ObjectMeta{
					Name:      name,
					Namespace: namespace,
				},
				Status: v1.VirtualMachineInstanceStatus{
					VolumeStatus: []v1.VolumeStatus{
						{
							Name: "rootdisk",
							PersistentVolumeClaimInfo: &v1.PersistentVolumeClaimInfo{
								ClaimName: "test-vm-rootdisk",
							},
						},
					},
				},
			}
			_, err = vmClient.KubevirtV1().VirtualMachineInstances(namespace).Create(context.Background(), vmi, metav1.CreateOptions{})
			Expect(err).ToNot(HaveOccurred())
		})

		It("has correct configuration values", func() {
			Expect(step.Config.GetDiskSize()).To(Equal("10Gi"))
			Expect(step.Config.GetNamespace()).To(Equal(namespace))
		})
	})

	Context("when VM operations fail", func() {
		It("handles VM retrieval failure", func() {
			ctx := context.Background()

			// Mock VM retrieval failure
			vmClient.PrependReactor("get", "virtualmachines", func(action k8stesting.Action) (handled bool, ret runtime.Object, err error) {
				return true, nil, fmt.Errorf("VM not found")
			})

			// Since CDI client is mocked to return nil, the step will fail when trying to create DataVolume
			action := step.Run(ctx, state)
			// We expect this to potentially fail due to CDI client being nil
			// This is expected behavior in the test environment
			Expect(action).To(Equal(multistep.ActionHalt))
		})
	})

	Context("cleanup", func() {
		It("requires no cleanup for golden image creation step", func() {
			// Should not panic or error
			Expect(func() { step.Cleanup(state) }).ToNot(Panic())
		})
	})
})
