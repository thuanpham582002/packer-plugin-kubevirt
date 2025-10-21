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

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	fakek8sclient "k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

var _ = Describe("StepCreateCloudInit", func() {
	const (
		namespace = "test-ns"
		name      = "test-vm"
	)

	var (
		ctrl       *gomock.Controller
		kubeClient *fakek8sclient.Clientset
		state      *multistep.BasicStateBag
		step       *steps.StepCreateCloudInit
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

		userData := `#cloud-config
packages:
  - nginx
  - git

runcmd:
  - systemctl enable nginx
  - systemctl start nginx`

		networkData := `network:
  version: 2
  renderer: networkd
  ethernets:
    eth0:
      dhcp4: true`

		config = &cloud.Config{
			Name:                 name,
			Namespace:            namespace,
			CloudInitUserData:    userData,
			CloudInitNetworkData: networkData,
		}

		step = &steps.StepCreateCloudInit{
			Config: config,
			Client: kubeClient,
		}
	})

	AfterEach(func() {
		ctrl.Finish()
	})

	Context("when creating cloud-init secret", func() {
		It("creates secret successfully with both user data and network data", func() {
			ctx := context.Background()

			// Expect secret creation
			kubeClient.PrependReactor("create", "secrets", func(action k8stesting.Action) (handled bool, ret runtime.Object, err error) {
				createAction := action.(k8stesting.CreateAction)
				secret := createAction.GetObject().(*corev1.Secret)

				Expect(secret.Name).To(Equal(name + "-cloudinit"))
				Expect(secret.Namespace).To(Equal(namespace))
				Expect(secret.StringData["userdata"]).To(ContainSubstring("nginx"))
				Expect(secret.StringData["userdata"]).To(ContainSubstring("systemctl enable nginx"))
				Expect(secret.StringData["networkdata"]).To(ContainSubstring("dhcp4: true"))
				Expect(secret.Labels["app.kubernetes.io/name"]).To(Equal("packer-builder"))
				Expect(secret.Labels["app.kubernetes.io/component"]).To(Equal("cloud-init"))

				return true, secret, nil
			})

			action := step.Run(ctx, state)
			Expect(action).To(Equal(multistep.ActionContinue))
		})

		It("creates secret successfully with only user data", func() {
			ctx := context.Background()

			// Config with only user data
			config.CloudInitNetworkData = ""
			step = &steps.StepCreateCloudInit{
				Config: config,
				Client: kubeClient,
			}

			kubeClient.PrependReactor("create", "secrets", func(action k8stesting.Action) (handled bool, ret runtime.Object, err error) {
				createAction := action.(k8stesting.CreateAction)
				secret := createAction.GetObject().(*corev1.Secret)

				Expect(secret.StringData["userdata"]).To(ContainSubstring("nginx"))
				Expect(secret.StringData).NotTo(HaveKey("networkdata"))

				return true, secret, nil
			})

			action := step.Run(ctx, state)
			Expect(action).To(Equal(multistep.ActionContinue))
		})

		It("adds cleanup commands when auto-cleanup is enabled", func() {
			ctx := context.Background()

			// Config with auto-cleanup enabled
			config.AutoCleanupCloudInit = true
			step = &steps.StepCreateCloudInit{
				Config: config,
				Client: kubeClient,
			}

			kubeClient.PrependReactor("create", "secrets", func(action k8stesting.Action) (handled bool, ret runtime.Object, err error) {
				createAction := action.(k8stesting.CreateAction)
				secret := createAction.GetObject().(*corev1.Secret)

				userData := secret.StringData["userdata"]
				Expect(userData).To(ContainSubstring("Golden Image Cleanup Commands"))
				Expect(userData).To(ContainSubstring("cloud-init clean --logs"))
				Expect(userData).To(ContainSubstring("apt-get autoremove -y"))

				return true, secret, nil
			})

			action := step.Run(ctx, state)
			Expect(action).To(Equal(multistep.ActionContinue))
		})

		It("handles existing runcmd section correctly", func() {
			ctx := context.Background()

			// Config with existing runcmd
			config.CloudInitUserData = `#cloud-config
runcmd:
  - echo "First command"
  - echo "Second command"`
			step = &steps.StepCreateCloudInit{
				Config: config,
				Client: kubeClient,
			}

			kubeClient.PrependReactor("create", "secrets", func(action k8stesting.Action) (handled bool, ret runtime.Object, err error) {
				createAction := action.(k8stesting.CreateAction)
				secret := createAction.GetObject().(*corev1.Secret)

				userData := secret.StringData["userdata"]
				Expect(userData).To(ContainSubstring("echo \"First command\""))
				Expect(userData).To(ContainSubstring("echo \"Second command\""))

				return true, secret, nil
			})

			action := step.Run(ctx, state)
			Expect(action).To(Equal(multistep.ActionContinue))
		})
	})

	Context("when secret creation fails", func() {
		It("returns halt action on error", func() {
			ctx := context.Background()

			// Force an error on secret creation
			kubeClient.PrependReactor("create", "secrets", func(action k8stesting.Action) (handled bool, ret runtime.Object, err error) {
				return true, nil, fmt.Errorf("failed to create secret")
			})

			action := step.Run(ctx, state)
			Expect(action).To(Equal(multistep.ActionHalt))
			Expect(uiErr.String()).To(ContainSubstring("Failed to create cloud-init Secret"))
		})
	})

	Context("cleanup", func() {
		It("deletes the secret during cleanup", func() {
			// Create the secret first so it exists for deletion
			secret := &corev1.Secret{
				ObjectMeta: metav1.ObjectMeta{
					Name:      name + "-cloudinit",
					Namespace: namespace,
				},
				StringData: map[string]string{
					"userdata": "test data",
				},
			}

			_, err := kubeClient.CoreV1().Secrets(namespace).Create(context.Background(), secret, metav1.CreateOptions{})
			Expect(err).ToNot(HaveOccurred())

			// Expect secret deletion
			kubeClient.PrependReactor("delete", "secrets", func(action k8stesting.Action) (handled bool, ret runtime.Object, err error) {
				deleteAction := action.(k8stesting.DeleteAction)
				Expect(deleteAction.GetName()).To(Equal(name + "-cloudinit"))
				Expect(deleteAction.GetNamespace()).To(Equal(namespace))
				return true, nil, nil
			})

			step.Cleanup(state)

			// Verify secret was deleted
			_, err = kubeClient.CoreV1().Secrets(namespace).Get(context.Background(), name+"-cloudinit", metav1.GetOptions{})
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("not found"))
		})

		It("handles cleanup errors gracefully", func() {
			// Expect secret deletion with error
			kubeClient.PrependReactor("delete", "secrets", func(action k8stesting.Action) (handled bool, ret runtime.Object, err error) {
				return true, nil, fmt.Errorf("failed to delete secret")
			})

			// Should not panic on error
			Expect(func() { step.Cleanup(state) }).ToNot(Panic())
		})
	})
})
