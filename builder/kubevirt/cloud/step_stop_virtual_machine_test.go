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
	k8stesting "k8s.io/client-go/testing"
	v1 "kubevirt.io/api/core/v1"
	"kubevirt.io/client-go/kubecli"
	kubevirtfake "kubevirt.io/client-go/kubevirt/fake"
)

var _ = Describe("StepStopVirtualMachine", func() {
	const (
		namespace = "test-ns"
		name      = "test-vm"
	)

	var (
		ctrl       *gomock.Controller
		virtClient kubecli.KubevirtClient
		vmClient   *kubevirtfake.Clientset
		state      *multistep.BasicStateBag
		step       *steps.StepStopVirtualMachine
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

		vmClient = kubevirtfake.NewSimpleClientset()

		config = &cloud.Config{
			Name:      name,
			Namespace: namespace,
		}

		// Setup KubeVirt client mock
		kubecli.GetKubevirtClientFromClientConfig = kubecli.GetMockKubevirtClientFromClientConfig
		kubecli.MockKubevirtClientInstance = kubecli.NewMockKubevirtClient(ctrl)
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

		virtClient, _ = kubecli.GetKubevirtClientFromClientConfig(nil)

		step = &steps.StepStopVirtualMachine{
			Config: config,
			Client: virtClient,
		}

		// Set VM name in state (normally set by previous step)
		state.Put("vm_name", name)
	})

	AfterEach(func() {
		ctrl.Finish()
	})

	Context("when stopping VM", func() {
		BeforeEach(func() {
			// Create a running VM
			vm := &v1.VirtualMachine{
				ObjectMeta: metav1.ObjectMeta{
					Name:      name,
					Namespace: namespace,
				},
				Spec: v1.VirtualMachineSpec{
					RunStrategy: &[]v1.VirtualMachineRunStrategy{"Always"}[0],
				},
			}
			_, err := vmClient.KubevirtV1().VirtualMachines(namespace).Create(context.Background(), vm, metav1.CreateOptions{})
			Expect(err).ToNot(HaveOccurred())

			// Create a running VMI
			vmi := &v1.VirtualMachineInstance{
				ObjectMeta: metav1.ObjectMeta{
					Name:      name,
					Namespace: namespace,
				},
				Status: v1.VirtualMachineInstanceStatus{
					Phase: v1.Running,
				},
			}
			_, err = vmClient.KubevirtV1().VirtualMachineInstances(namespace).Create(context.Background(), vmi, metav1.CreateOptions{})
			Expect(err).ToNot(HaveOccurred())
		})

		It("stops VM successfully", func() {
			ctx := context.Background()

			// Expect VM stop
			vmClient.PrependReactor("patch", "virtualmachines", func(action k8stesting.Action) (handled bool, ret runtime.Object, err error) {
				patchAction := action.(k8stesting.PatchAction)
				Expect(patchAction.GetName()).To(Equal(name))
				Expect(patchAction.GetNamespace()).To(Equal(namespace))
				return true, nil, nil
			})

			// Mock VM status check - VM is stopped
			vmClient.PrependReactor("get", "virtualmachines", func(action k8stesting.Action) (handled bool, ret runtime.Object, err error) {
				getAction := action.(k8stesting.GetAction)
				vm := &v1.VirtualMachine{
					ObjectMeta: metav1.ObjectMeta{
						Name:      getAction.GetName(),
						Namespace: getAction.GetNamespace(),
					},
					Status: v1.VirtualMachineStatus{
						PrintableStatus: "Stopped",
					},
				}
				return true, vm, nil
			})

			action := step.Run(ctx, state)
			Expect(action).To(Equal(multistep.ActionContinue))
			Expect(uiErr.String()).To(ContainSubstring("Stopping VM"))
			Expect(uiErr.String()).To(ContainSubstring("VM stopped successfully"))
		})

		It("waits for VM to stop completely", func() {
			ctx := context.Background()

			// Expect VM stop
			vmClient.PrependReactor("patch", "virtualmachines", func(action k8stesting.Action) (handled bool, ret runtime.Object, err error) {
				return true, nil, nil
			})

			// First VM check shows stopping, second shows stopped
			callCount := 0
			vmClient.PrependReactor("get", "virtualmachines", func(action k8stesting.Action) (handled bool, ret runtime.Object, err error) {
				callCount++
				getAction := action.(k8stesting.GetAction)
				vm := &v1.VirtualMachine{
					ObjectMeta: metav1.ObjectMeta{
						Name:      getAction.GetName(),
						Namespace: getAction.GetNamespace(),
					},
				}

				if callCount == 1 {
					vm.Status.PrintableStatus = "Stopping"
				} else {
					vm.Status.PrintableStatus = "Stopped"
				}

				return true, vm, nil
			})

			action := step.Run(ctx, state)
			Expect(action).To(Equal(multistep.ActionContinue))
			Expect(callCount).To(BeNumerically(">", 1)) // Should have polled multiple times
		})

		It("recognizes VM as stopped when VMI no longer exists", func() {
			ctx := context.Background()

			// Expect VM stop
			vmClient.PrependReactor("patch", "virtualmachines", func(action k8stesting.Action) (handled bool, ret runtime.Object, err error) {
				return true, nil, nil
			})

			// VM check shows not stopped, but VMI check fails (VMI deleted)
			vmClient.PrependReactor("get", "virtualmachines", func(action k8stesting.Action) (handled bool, ret runtime.Object, err error) {
				vm := &v1.VirtualMachine{
					ObjectMeta: metav1.ObjectMeta{
						Name:      action.(k8stesting.GetAction).GetName(),
						Namespace: action.(k8stesting.GetAction).GetNamespace(),
					},
					Status: v1.VirtualMachineStatus{
						PrintableStatus: "Running", // Still shows running
					},
				}
				return true, vm, nil
			})

			// VMI check fails - VMI was deleted
			vmClient.PrependReactor("get", "virtualmachineinstances", func(action k8stesting.Action) (handled bool, ret runtime.Object, err error) {
				return true, nil, fmt.Errorf("virtualmachineinstance \"test-vm\" not found")
			})

			action := step.Run(ctx, state)
			Expect(action).To(Equal(multistep.ActionContinue))
		})

		It("recognizes VM as stopped when VMI is in Succeeded phase", func() {
			ctx := context.Background()

			// Expect VM stop
			vmClient.PrependReactor("patch", "virtualmachines", func(action k8stesting.Action) (handled bool, ret runtime.Object, err error) {
				return true, nil, nil
			})

			// VM check shows not stopped
			vmClient.PrependReactor("get", "virtualmachines", func(action k8stesting.Action) (handled bool, ret runtime.Object, err error) {
				vm := &v1.VirtualMachine{
					Status: v1.VirtualMachineStatus{
						PrintableStatus: "Running",
					},
				}
				return true, vm, nil
			})

			// But VMI is in Succeeded phase
			vmClient.PrependReactor("get", "virtualmachineinstances", func(action k8stesting.Action) (handled bool, ret runtime.Object, err error) {
				vmi := &v1.VirtualMachineInstance{
					Status: v1.VirtualMachineInstanceStatus{
						Phase: v1.Succeeded,
					},
				}
				return true, vmi, nil
			})

			action := step.Run(ctx, state)
			Expect(action).To(Equal(multistep.ActionContinue))
		})
	})

	Context("when stopping VM fails", func() {
		It("returns halt action when VM stop fails", func() {
			ctx := context.Background()

			// Create a VM to stop
			vm := &v1.VirtualMachine{
				ObjectMeta: metav1.ObjectMeta{
					Name:      name,
					Namespace: namespace,
				},
			}
			_, err := vmClient.KubevirtV1().VirtualMachines(namespace).Create(context.Background(), vm, metav1.CreateOptions{})
			Expect(err).ToNot(HaveOccurred())

			// Force an error on VM stop
			vmClient.PrependReactor("patch", "virtualmachines", func(action k8stesting.Action) (handled bool, ret runtime.Object, err error) {
				return true, nil, fmt.Errorf("failed to stop VM")
			})

			action := step.Run(ctx, state)
			Expect(action).To(Equal(multistep.ActionHalt))
			Expect(uiErr.String()).To(ContainSubstring("Failed to stop VM"))
		})

		It("returns halt action when VM never stops", func() {
			ctx := context.Background()

			// Create a VM
			vm := &v1.VirtualMachine{
				ObjectMeta: metav1.ObjectMeta{
					Name:      name,
					Namespace: namespace,
				},
			}
			_, err := vmClient.KubevirtV1().VirtualMachines(namespace).Create(context.Background(), vm, metav1.CreateOptions{})
			Expect(err).ToNot(HaveOccurred())

			// Expect VM stop to succeed
			vmClient.PrependReactor("patch", "virtualmachines", func(action k8stesting.Action) (handled bool, ret runtime.Object, err error) {
				return true, nil, nil
			})

			// But VM never becomes stopped
			vmClient.PrependReactor("get", "virtualmachines", func(action k8stesting.Action) (handled bool, ret runtime.Object, err error) {
				vm := &v1.VirtualMachine{
					Status: v1.VirtualMachineStatus{
						PrintableStatus: "Running", // Always running
					},
				}
				return true, vm, nil
			})

			// And VMI is always running
			vmClient.PrependReactor("get", "virtualmachineinstances", func(action k8stesting.Action) (handled bool, ret runtime.Object, err error) {
				vmi := &v1.VirtualMachineInstance{
					Status: v1.VirtualMachineInstanceStatus{
						Phase: v1.Running,
					},
				}
				return true, vmi, nil
			})

			action := step.Run(ctx, state)
			Expect(action).To(Equal(multistep.ActionHalt))
			Expect(uiErr.String()).To(ContainSubstring("VM failed to stop"))
		})
	})

	Context("cleanup", func() {
		It("requires no cleanup for stop VM step", func() {
			// Should not panic or error
			Expect(func() { step.Cleanup(state) }).ToNot(Panic())
		})
	})
})
