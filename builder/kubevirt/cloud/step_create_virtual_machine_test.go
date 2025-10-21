// Copyright (c) Red Hat, Inc.
// SPDX-License-Identifier: MPL-2.0

package cloud_test

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/golang/mock/gomock"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/hashicorp/packer-plugin-kubevirt/builder/kubevirt/cloud"
	"github.com/hashicorp/packer-plugin-kubevirt/builder/kubevirt/cloud/steps"
	"github.com/hashicorp/packer-plugin-sdk/multistep"
	"github.com/hashicorp/packer-plugin-sdk/packer"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	fakek8sclient "k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
	v1 "kubevirt.io/api/core/v1"
	"kubevirt.io/client-go/kubecli"
	kubevirtfake "kubevirt.io/client-go/kubevirt/fake"
)

var _ = Describe("StepCreateVirtualMachine", func() {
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
		step       *steps.StepCreateVirtualMachine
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

		kubeClient = fakek8sclient.NewSimpleClientset()
		vmClient = kubevirtfake.NewSimpleClientset()

		config = &cloud.Config{
			Name:                 name,
			Namespace:            namespace,
			CloudImageVolumeName: "test-cloud-image",
			DiskSize:             "10Gi",
			InstanceType:         "cx1.medium",
			Preference:           "ubuntu",
			Communicator:         "ssh",
			SSHUsername:          "ubuntu",
			SSHWaitTimeout:       5 * time.Minute,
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

		virtClient, _ = kubecli.GetKubevirtClientFromClientConfig(nil)

		step = &steps.StepCreateVirtualMachine{
			Config: config,
			Client: virtClient,
		}
	})

	AfterEach(func() {
		ctrl.Finish()
	})

	Context("when creating VM", func() {
		It("creates VM successfully with default configuration", func() {
			ctx := context.Background()

			// Expect VM creation
			kubeClient.PrependReactor("create", "virtualmachines", func(action k8stesting.Action) (handled bool, ret runtime.Object, err error) {
				createAction := action.(k8stesting.CreateAction)
				vm := createAction.GetObject().(*v1.VirtualMachine)

				Expect(vm.Name).To(Equal(name))
				Expect(vm.Namespace).To(Equal(namespace))
				Expect(vm.Spec.RunStrategy).ToNot(BeNil())
				Expect(*vm.Spec.RunStrategy).To(Equal(v1.RunStrategyAlways))
				Expect(vm.Spec.Template.Spec.Domain.Resources.Requests[corev1.ResourceStorage]).To(
					Equal(resource.MustParse("10Gi")))
				Expect(vm.Labels["app.kubernetes.io/name"]).To(Equal("packer-builder"))
				Expect(vm.Labels["app.kubernetes.io/component"]).To(Equal("cloud-builder"))

				// Check networks
				Expect(len(vm.Spec.Template.Spec.Networks)).To(Equal(1))
				Expect(vm.Spec.Template.Spec.Networks[0].Name).To(Equal("default"))
				Expect(vm.Spec.Template.Spec.Networks[0].Pod).ToNot(BeNil())

				return true, vm, nil
			})

			// Mock VM readiness check
			kubeClient.PrependReactor("get", "virtualmachines", func(action k8stesting.Action) (handled bool, ret runtime.Object, err error) {
				getAction := action.(k8stesting.GetAction)
				vm := &v1.VirtualMachine{
					ObjectMeta: metav1.ObjectMeta{
						Name:      getAction.GetName(),
						Namespace: getAction.GetNamespace(),
					},
					Status: v1.VirtualMachineStatus{
						Ready: true,
					},
				}
				return true, vm, nil
			})

			action := step.Run(ctx, state)
			Expect(action).To(Equal(multistep.ActionContinue))
			Expect(state.Get("vm_name")).To(Equal(name))
		})

		It("creates VM with custom instance type and preference", func() {
			ctx := context.Background()

			config.InstanceType = "cx1.large"
			config.Preference = "fedora"
			step = &steps.StepCreateVirtualMachine{
				Config: config,
				Client: virtClient,
			}

			kubeClient.PrependReactor("create", "virtualmachines", func(action k8stesting.Action) (handled bool, ret runtime.Object, err error) {
				createAction := action.(k8stesting.CreateAction)
				vm := createAction.GetObject().(*v1.VirtualMachine)

				Expect(vm.Spec.Instancetype.Name).To(Equal("cx1.large"))
				Expect(vm.Spec.Preference.Name).To(Equal("fedora"))

				return true, vm, nil
			})

			// Mock VM readiness
			kubeClient.PrependReactor("get", "virtualmachines", func(action k8stesting.Action) (handled bool, ret runtime.Object, err error) {
				vm := &v1.VirtualMachine{
					Status: v1.VirtualMachineStatus{Ready: true},
				}
				return true, vm, nil
			})

			action := step.Run(ctx, state)
			Expect(action).To(Equal(multistep.ActionContinue))
		})

		It("creates VM with custom storage class", func() {
			ctx := context.Background()

			config.StorageClassName = "fast-ssd"
			step = &steps.StepCreateVirtualMachine{
				Config: config,
				Client: virtClient,
			}

			kubeClient.PrependReactor("create", "virtualmachines", func(action k8stesting.Action) (handled bool, ret runtime.Object, err error) {
				createAction := action.(k8stesting.CreateAction)
				vm := createAction.GetObject().(*v1.VirtualMachine)

				// Check the DataVolumeTemplate has the right storage class
				dvt := vm.Spec.DataVolumeTemplates[0]
				Expect(dvt.Spec.Storage.StorageClassName).To(Equal(&[]string{"fast-ssd"}[0]))

				return true, vm, nil
			})

			// Mock VM readiness
			kubeClient.PrependReactor("get", "virtualmachines", func(action k8stesting.Action) (handled bool, ret runtime.Object, err error) {
				vm := &v1.VirtualMachine{
					Status: v1.VirtualMachineStatus{Ready: true},
				}
				return true, vm, nil
			})

			action := step.Run(ctx, state)
			Expect(action).To(Equal(multistep.ActionContinue))
		})
	})

	Context("when VM creation fails", func() {
		It("returns halt action on creation error", func() {
			ctx := context.Background()

			// Force an error on VM creation
			kubeClient.PrependReactor("create", "virtualmachines", func(action k8stesting.Action) (handled bool, ret runtime.Object, err error) {
				return true, nil, fmt.Errorf("failed to create VM")
			})

			action := step.Run(ctx, state)
			Expect(action).To(Equal(multistep.ActionHalt))
			Expect(uiErr.String()).To(ContainSubstring("Failed to create VirtualMachine"))
		})

		It("returns halt action when VM fails to become ready", func() {
			ctx := context.Background()

			// VM creation succeeds
			kubeClient.PrependReactor("create", "virtualmachines", func(action k8stesting.Action) (handled bool, ret runtime.Object, err error) {
				vm := &v1.VirtualMachine{
					ObjectMeta: metav1.ObjectMeta{
						Name:      name,
						Namespace: namespace,
					},
				}
				return true, vm, nil
			})

			// But readiness check fails (VM never becomes ready)
			kubeClient.PrependReactor("get", "virtualmachines", func(action k8stesting.Action) (handled bool, ret runtime.Object, err error) {
				vm := &v1.VirtualMachine{
					Status: v1.VirtualMachineStatus{
						Ready: false,
					},
				}
				return true, vm, nil
			})

			// Use a short timeout for testing
			config.SSHWaitTimeout = 1 * time.Second
			step = &steps.StepCreateVirtualMachine{
				Config: config,
				Client: virtClient,
			}

			action := step.Run(ctx, state)
			Expect(action).To(Equal(multistep.ActionHalt))
			Expect(uiErr.String()).To(ContainSubstring("VM failed to become ready"))
		})
	})

	Context("cleanup", func() {
		It("stops and deletes VM when KeepVM is false", func() {
			// Create a VM first
			vm := &v1.VirtualMachine{
				ObjectMeta: metav1.ObjectMeta{
					Name:      name,
					Namespace: namespace,
				},
			}
			_, err := vmClient.KubevirtV1().VirtualMachines(namespace).Create(context.Background(), vm, metav1.CreateOptions{})
			Expect(err).ToNot(HaveOccurred())

			// Set VM name in state
			state.Put("vm_name", name)

			// Expect VM stop
			vmClient.PrependReactor("patch", "virtualmachines", func(action k8stesting.Action) (handled bool, ret runtime.Object, err error) {
				patchAction := action.(k8stesting.PatchAction)
				Expect(patchAction.GetName()).To(Equal(name))
				Expect(patchAction.GetNamespace()).To(Equal(namespace))
				return true, nil, nil
			})

			// Expect VM deletion
			vmClient.PrependReactor("delete", "virtualmachines", func(action k8stesting.Action) (handled bool, ret runtime.Object, err error) {
				deleteAction := action.(k8stesting.DeleteAction)
				Expect(deleteAction.GetName()).To(Equal(name))
				Expect(deleteAction.GetNamespace()).To(Equal(namespace))
				return true, nil, nil
			})

			step.Cleanup(state)

			// Verify VM was deleted
			_, err = vmClient.KubevirtV1().VirtualMachines(namespace).Get(context.Background(), name, metav1.GetOptions{})
			Expect(err).To(HaveOccurred())
		})

		It("keeps VM when KeepVM is true", func() {
			// Create a VM first
			vm := &v1.VirtualMachine{
				ObjectMeta: metav1.ObjectMeta{
					Name:      name,
					Namespace: namespace,
				},
			}
			_, err := vmClient.KubevirtV1().VirtualMachines(namespace).Create(context.Background(), vm, metav1.CreateOptions{})
			Expect(err).ToNot(HaveOccurred())

			// Set VM name in state
			state.Put("vm_name", name)

			// Set KeepVM to true
			config.KeepVM = true
			step = &steps.StepCreateVirtualMachine{
				Config: config,
				Client: virtClient,
			}

			step.Cleanup(state)

			// Verify VM still exists
			_, err = vmClient.KubevirtV1().VirtualMachines(namespace).Get(context.Background(), name, metav1.GetOptions{})
			Expect(err).ToNot(HaveOccurred())
		})

		It("handles cleanup errors gracefully", func() {
			// Set VM name in state
			state.Put("vm_name", name)

			// Expect error on VM stop
			vmClient.PrependReactor("patch", "virtualmachines", func(action k8stesting.Action) (handled bool, ret runtime.Object, err error) {
				return true, nil, fmt.Errorf("failed to stop VM")
			})

			// Should not panic on error
			Expect(func() { step.Cleanup(state) }).ToNot(Panic())
		})
	})
})
