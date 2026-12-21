//go:build e2e
// +build e2e

/*
Copyright 2026.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	corev1 "k8s.io/api/core/v1"

	configv1alpha1 "github.com/eminaktas/kubedns-shepherd/api/v1alpha1"
	"github.com/eminaktas/kubedns-shepherd/test/utils"
)

// namespace where the project is deployed in
const namespace = "kubedns-shepherd-system"

// serviceAccountName created for the project
const serviceAccountName = "kubedns-shepherd-controller-manager"

// metricsServiceName is the name of the metrics service of the project
const metricsServiceName = "kubedns-shepherd-controller-manager-metrics-service"

// metricsRoleBindingName is the name of the RBAC that will be created to allow get the metrics data
const metricsRoleBindingName = "kubedns-shepherd-metrics-binding"

var _ = Describe("Manager", Ordered, func() {
	var controllerPodName string

	// Before running the tests, set up the environment by creating the namespace,
	// enforce the restricted security policy to the namespace, installing CRDs,
	// and deploying the controller.
	BeforeAll(func() {
		By("creating manager namespace")
		cmd := exec.Command("kubectl", "create", "ns", namespace)
		_, err := utils.Run(cmd)
		Expect(err).NotTo(HaveOccurred(), "Failed to create namespace")

		By("labeling the namespace to enforce the restricted security policy")
		cmd = exec.Command("kubectl", "label", "--overwrite", "ns", namespace,
			"pod-security.kubernetes.io/enforce=restricted")
		_, err = utils.Run(cmd)
		Expect(err).NotTo(HaveOccurred(), "Failed to label namespace with restricted policy")

		By("installing CRDs")
		cmd = exec.Command("make", "install")
		_, err = utils.Run(cmd)
		Expect(err).NotTo(HaveOccurred(), "Failed to install CRDs")

		By("deploying the controller-manager")
		cmd = exec.Command("make", "deploy", fmt.Sprintf("IMG=%s", managerImage))
		_, err = utils.Run(cmd)
		Expect(err).NotTo(HaveOccurred(), "Failed to deploy the controller-manager")
	})

	// After all tests have been executed, clean up by undeploying the controller, uninstalling CRDs,
	// and deleting the namespace.
	AfterAll(func() {
		By("cleaning up the curl pod for metrics")
		cmd := exec.Command("kubectl", "delete", "pod", "curl-metrics", "-n", namespace)
		_, _ = utils.Run(cmd)

		By("undeploying the controller-manager")
		cmd = exec.Command("make", "undeploy")
		_, _ = utils.Run(cmd)

		By("uninstalling CRDs")
		cmd = exec.Command("make", "uninstall")
		_, _ = utils.Run(cmd)

		By("removing manager namespace")
		cmd = exec.Command("kubectl", "delete", "ns", namespace)
		_, _ = utils.Run(cmd)
	})

	// After each test, check for failures and collect logs, events,
	// and pod descriptions for debugging.
	AfterEach(func() {
		specReport := CurrentSpecReport()
		if specReport.Failed() {
			By("Fetching controller manager pod logs")
			cmd := exec.Command("kubectl", "logs", controllerPodName, "-n", namespace)
			controllerLogs, err := utils.Run(cmd)
			if err == nil {
				_, _ = fmt.Fprintf(GinkgoWriter, "Controller logs:\n %s", controllerLogs)
			} else {
				_, _ = fmt.Fprintf(GinkgoWriter, "Failed to get Controller logs: %s", err)
			}

			By("Fetching Kubernetes events")
			cmd = exec.Command("kubectl", "get", "events", "-n", namespace, "--sort-by=.lastTimestamp")
			eventsOutput, err := utils.Run(cmd)
			if err == nil {
				_, _ = fmt.Fprintf(GinkgoWriter, "Kubernetes events:\n%s", eventsOutput)
			} else {
				_, _ = fmt.Fprintf(GinkgoWriter, "Failed to get Kubernetes events: %s", err)
			}

			By("Fetching curl-metrics logs")
			cmd = exec.Command("kubectl", "logs", "curl-metrics", "-n", namespace)
			metricsOutput, err := utils.Run(cmd)
			if err == nil {
				_, _ = fmt.Fprintf(GinkgoWriter, "Metrics logs:\n %s", metricsOutput)
			} else {
				_, _ = fmt.Fprintf(GinkgoWriter, "Failed to get curl-metrics logs: %s", err)
			}

			By("Fetching controller manager pod description")
			cmd = exec.Command("kubectl", "describe", "pod", controllerPodName, "-n", namespace)
			podDescription, err := utils.Run(cmd)
			if err == nil {
				fmt.Println("Pod description:\n", podDescription)
			} else {
				fmt.Println("Failed to describe controller pod")
			}
		}
	})

	SetDefaultEventuallyTimeout(2 * time.Minute)
	SetDefaultEventuallyPollingInterval(time.Second)

	Context("Manager", func() {
		It("should run successfully", func() {
			By("validating that the controller-manager pod is running as expected")
			verifyControllerUp := func(g Gomega) {
				By("getting the name of the controller-manager pod")
				cmd := exec.Command("kubectl", "get",
					"pods", "-l", "control-plane=controller-manager",
					"-o", "go-template={{ range .items }}"+
						"{{ if not .metadata.deletionTimestamp }}"+
						"{{ .metadata.name }}"+
						"{{ \"\\n\" }}{{ end }}{{ end }}",
					"-n", namespace,
				)

				podOutput, err := utils.Run(cmd)
				g.Expect(err).NotTo(HaveOccurred(), "Failed to retrieve controller-manager pod information")
				podNames := utils.GetNonEmptyLines(podOutput)
				g.Expect(podNames).To(HaveLen(1), "expected 1 controller pod running")
				controllerPodName = podNames[0]
				g.Expect(controllerPodName).To(ContainSubstring("controller-manager"))

				By("validating the pod's status")
				cmd = exec.Command("kubectl", "get",
					"pods", controllerPodName, "-o", "jsonpath={.status.phase}",
					"-n", namespace,
				)
				output, err := utils.Run(cmd)
				g.Expect(err).NotTo(HaveOccurred())
				g.Expect(output).To(Equal("Running"), "Incorrect controller-manager pod status")
			}
			Eventually(verifyControllerUp).Should(Succeed())
		})

		It("should ensure the metrics endpoint is serving metrics", func() {
			By("creating a ClusterRoleBinding for the service account to allow access to metrics")
			cmd := exec.Command("kubectl", "create", "clusterrolebinding", metricsRoleBindingName,
				"--clusterrole=kubedns-shepherd-metrics-reader",
				fmt.Sprintf("--serviceaccount=%s:%s", namespace, serviceAccountName),
			)
			_, err := utils.Run(cmd)
			Expect(err).NotTo(HaveOccurred(), "Failed to create ClusterRoleBinding")

			By("validating that the metrics service is available")
			cmd = exec.Command("kubectl", "get", "service", metricsServiceName, "-n", namespace)
			_, err = utils.Run(cmd)
			Expect(err).NotTo(HaveOccurred(), "Metrics service should exist")

			By("getting the service account token")
			token, err := serviceAccountToken()
			Expect(err).NotTo(HaveOccurred())
			Expect(token).NotTo(BeEmpty())

			By("ensuring the controller pod is ready")
			verifyControllerPodReady := func(g Gomega) {
				cmd := exec.Command("kubectl", "get", "pod", controllerPodName, "-n", namespace,
					"-o", "jsonpath={.status.conditions[?(@.type=='Ready')].status}")
				output, err := utils.Run(cmd)
				g.Expect(err).NotTo(HaveOccurred())
				g.Expect(output).To(Equal("True"), "Controller pod not ready")
			}
			Eventually(verifyControllerPodReady, 3*time.Minute, time.Second).Should(Succeed())

			By("verifying that the controller manager is serving the metrics server")
			verifyMetricsServerStarted := func(g Gomega) {
				cmd := exec.Command("kubectl", "logs", controllerPodName, "-n", namespace)
				output, err := utils.Run(cmd)
				g.Expect(err).NotTo(HaveOccurred())
				g.Expect(output).To(ContainSubstring("Serving metrics server"),
					"Metrics server not yet started")
			}
			Eventually(verifyMetricsServerStarted, 3*time.Minute, time.Second).Should(Succeed())

			By("waiting for the webhook service endpoints to be ready")
			verifyWebhookEndpointsReady := func(g Gomega) {
				cmd := exec.Command("kubectl", "get", "endpointslices.discovery.k8s.io", "-n", namespace,
					"-l", "kubernetes.io/service-name=kubedns-shepherd-webhook-service",
					"-o", "jsonpath={range .items[*]}{range .endpoints[*]}{.addresses[*]}{end}{end}")
				output, err := utils.Run(cmd)
				g.Expect(err).NotTo(HaveOccurred(), "Webhook endpoints should exist")
				g.Expect(output).ShouldNot(BeEmpty(), "Webhook endpoints not yet ready")
			}
			Eventually(verifyWebhookEndpointsReady, 3*time.Minute, time.Second).Should(Succeed())

			By("verifying the mutating webhook server is ready")
			verifyMutatingWebhookReady := func(g Gomega) {
				cmd := exec.Command("kubectl", "get", "mutatingwebhookconfigurations.admissionregistration.k8s.io",
					"kubedns-shepherd-mutating-webhook-configuration",
					"-o", "jsonpath={.webhooks[0].clientConfig.caBundle}")
				output, err := utils.Run(cmd)
				g.Expect(err).NotTo(HaveOccurred(), "MutatingWebhookConfiguration should exist")
				g.Expect(output).ShouldNot(BeEmpty(), "Mutating webhook CA bundle not yet injected")
			}
			Eventually(verifyMutatingWebhookReady, 3*time.Minute, time.Second).Should(Succeed())

			By("verifying the validating webhook server is ready")
			verifyValidatingWebhookReady := func(g Gomega) {
				cmd := exec.Command("kubectl", "get", "validatingwebhookconfigurations.admissionregistration.k8s.io",
					"kubedns-shepherd-validating-webhook-configuration",
					"-o", "jsonpath={.webhooks[0].clientConfig.caBundle}")
				output, err := utils.Run(cmd)
				g.Expect(err).NotTo(HaveOccurred(), "ValidatingWebhookConfiguration should exist")
				g.Expect(output).ShouldNot(BeEmpty(), "Validating webhook CA bundle not yet injected")
			}
			Eventually(verifyValidatingWebhookReady, 3*time.Minute, time.Second).Should(Succeed())

			By("waiting additional time for webhook server to stabilize")
			time.Sleep(5 * time.Second)

			// +kubebuilder:scaffold:e2e-metrics-webhooks-readiness

			By("creating the curl-metrics pod to access the metrics endpoint")
			cmd = exec.Command("kubectl", "run", "curl-metrics", "--restart=Never",
				"--namespace", namespace,
				"--image=curlimages/curl:latest",
				"--overrides",
				fmt.Sprintf(`{
					"spec": {
						"containers": [{
							"name": "curl",
							"image": "curlimages/curl:latest",
							"command": ["/bin/sh", "-c"],
							"args": [
								"for i in $(seq 1 30); do curl -v -k -H 'Authorization: Bearer %s' https://%s.%s.svc.cluster.local:8443/metrics && exit 0 || sleep 2; done; exit 1"
							],
							"securityContext": {
								"readOnlyRootFilesystem": true,
								"allowPrivilegeEscalation": false,
								"capabilities": {
									"drop": ["ALL"]
								},
								"runAsNonRoot": true,
								"runAsUser": 1000,
								"seccompProfile": {
									"type": "RuntimeDefault"
								}
							}
						}],
						"serviceAccountName": "%s"
					}
				}`, token, metricsServiceName, namespace, serviceAccountName))
			_, err = utils.Run(cmd)
			Expect(err).NotTo(HaveOccurred(), "Failed to create curl-metrics pod")

			By("waiting for the curl-metrics pod to complete.")
			verifyCurlUp := func(g Gomega) {
				cmd := exec.Command("kubectl", "get", "pods", "curl-metrics",
					"-o", "jsonpath={.status.phase}",
					"-n", namespace)
				output, err := utils.Run(cmd)
				g.Expect(err).NotTo(HaveOccurred())
				g.Expect(output).To(Equal("Succeeded"), "curl pod in wrong status")
			}
			Eventually(verifyCurlUp, 5*time.Minute).Should(Succeed())

			By("getting the metrics by checking curl-metrics logs")
			verifyMetricsAvailable := func(g Gomega) {
				metricsOutput, err := getMetricsOutput()
				g.Expect(err).NotTo(HaveOccurred(), "Failed to retrieve logs from curl pod")
				g.Expect(metricsOutput).NotTo(BeEmpty())
				g.Expect(metricsOutput).To(ContainSubstring("< HTTP/1.1 200 OK"))
			}
			Eventually(verifyMetricsAvailable, 2*time.Minute).Should(Succeed())
		})

		It("should provisioned cert-manager", func() {
			By("validating that cert-manager has the certificate Secret")
			verifyCertManager := func(g Gomega) {
				cmd := exec.Command("kubectl", "get", "secrets", "webhook-server-cert", "-n", namespace)
				_, err := utils.Run(cmd)
				g.Expect(err).NotTo(HaveOccurred())
			}
			Eventually(verifyCertManager).Should(Succeed())
		})

		It("should have CA injection for mutating webhooks", func() {
			By("checking CA injection for mutating webhooks")
			verifyCAInjection := func(g Gomega) {
				cmd := exec.Command("kubectl", "get",
					"mutatingwebhookconfigurations.admissionregistration.k8s.io",
					"kubedns-shepherd-mutating-webhook-configuration",
					"-o", "go-template={{ range .webhooks }}{{ .clientConfig.caBundle }}{{ end }}")
				mwhOutput, err := utils.Run(cmd)
				g.Expect(err).NotTo(HaveOccurred())
				g.Expect(len(mwhOutput)).To(BeNumerically(">", 10))
			}
			Eventually(verifyCAInjection).Should(Succeed())
		})

		It("should have CA injection for validating webhooks", func() {
			By("checking CA injection for validating webhooks")
			verifyCAInjection := func(g Gomega) {
				cmd := exec.Command("kubectl", "get",
					"validatingwebhookconfigurations.admissionregistration.k8s.io",
					"kubedns-shepherd-validating-webhook-configuration",
					"-o", "go-template={{ range .webhooks }}{{ .clientConfig.caBundle }}{{ end }}")
				vwhOutput, err := utils.Run(cmd)
				g.Expect(err).NotTo(HaveOccurred())
				g.Expect(len(vwhOutput)).To(BeNumerically(">", 10))
			}
			Eventually(verifyCAInjection).Should(Succeed())
		})

		// +kubebuilder:scaffold:e2e-webhooks-checks
	})

	Context("DNSClass", func() {
		const dnsClassSample = "config/samples/config_v1alpha1_dnsclass.yaml"
		const dnsClassName = "dnsclass-sample"

		It("should reject invalid DNSClasses", func() {
			By("applying a DNSClass with an unknown template key")
			cmd := exec.Command("kubectl", "apply", "-f", "config/samples/config_v1alpha1_dnsclass-invalid.yaml")
			output, err := utils.Run(cmd)
			Expect(err).To(HaveOccurred(), "DNSClass with an unknown template key should be rejected")
			Expect(output).To(ContainSubstring("invalid template key: InvalidKey"))

			By("applying a DNSClass that sets dnsConfig with a non-None dnsPolicy")
			cmd = exec.Command("kubectl", "apply", "-f", "-")
			cmd.Stdin = strings.NewReader(`
apiVersion: config.kubedns-shepherd.io/v1alpha1
kind: DNSClass
metadata:
  name: dnsclass-e2e-invalid-policy
spec:
  dnsPolicy: Default
  dnsConfig:
    nameservers:
      - 10.96.0.10
`)
			output, err = utils.Run(cmd)
			Expect(err).To(HaveOccurred(), "DNSClass with dnsConfig and dnsPolicy Default should be rejected")
			Expect(output).To(ContainSubstring("DNSConfig cannot be set when DNSPolicy is Default"))
		})

		It("should default and reconcile a valid DNSClass", func() {
			By("applying a valid DNSClass")
			cmd := exec.Command("kubectl", "apply", "-f", dnsClassSample)
			_, err := utils.Run(cmd)
			Expect(err).NotTo(HaveOccurred(), "Failed to apply DNSClass")

			By("verifying the defaulting webhook filled in the policies")
			dc, err := getDNSClass(dnsClassName)
			Expect(err).NotTo(HaveOccurred())
			Expect(dc.Spec.DNSPolicy).To(Equal(corev1.DNSNone))
			Expect(dc.Spec.AllowedDNSPolicies).To(ConsistOf(
				corev1.DNSClusterFirst, corev1.DNSClusterFirstWithHostNet, corev1.DNSNone))

			By("waiting for the controller to discover cluster fields and mark the DNSClass ready")
			Eventually(func(g Gomega) {
				dc, err := getDNSClass(dnsClassName)
				g.Expect(err).NotTo(HaveOccurred())
				g.Expect(dc.Status.State).To(Equal(configv1alpha1.StateReady))
				g.Expect(dc.Status.DiscoveredFields).NotTo(BeNil())
				g.Expect(dc.Status.DiscoveredFields.ClusterDomain).To(Equal("cluster.local"))
				g.Expect(dc.Status.DiscoveredFields.Nameservers).NotTo(BeEmpty())
			}).Should(Succeed())
		})

		It("should mutate the DNS config of pods in allowed namespaces only", func() {
			By("admitting a pod in the default namespace")
			// The webhook reads DNSClasses from the manager cache, which may briefly lag behind the status update.
			Eventually(func(g Gomega) {
				pod, err := dryRunPod("default")
				g.Expect(err).NotTo(HaveOccurred())
				g.Expect(pod.Annotations).To(HaveKeyWithValue("kubedns-shepherd.io/dns-class-name", dnsClassName))
				g.Expect(pod.Spec.DNSPolicy).To(Equal(corev1.DNSNone))
				g.Expect(pod.Spec.DNSConfig).NotTo(BeNil())
				g.Expect(pod.Spec.DNSConfig.Nameservers).To(Equal([]string{"10.96.0.10"}))
				g.Expect(pod.Spec.DNSConfig.Searches).To(Equal([]string{"svc.cluster.local"}))
			}).Should(Succeed())

			By("admitting a pod in the disabled kube-system namespace")
			pod, err := dryRunPod("kube-system")
			Expect(err).NotTo(HaveOccurred())
			Expect(pod.Annotations).NotTo(HaveKey("kubedns-shepherd.io/dns-class-name"))
			Expect(pod.Spec.DNSPolicy).To(Equal(corev1.DNSClusterFirst))
		})

		It("should stop mutating pods once the DNSClass is deleted", func() {
			By("deleting the DNSClass")
			cmd := exec.Command("kubectl", "delete", "-f", dnsClassSample)
			_, err := utils.Run(cmd)
			Expect(err).NotTo(HaveOccurred(), "Failed to delete DNSClass")

			By("admitting a pod in the default namespace")
			Eventually(func(g Gomega) {
				pod, err := dryRunPod("default")
				g.Expect(err).NotTo(HaveOccurred())
				g.Expect(pod.Annotations).NotTo(HaveKey("kubedns-shepherd.io/dns-class-name"))
				g.Expect(pod.Spec.DNSPolicy).To(Equal(corev1.DNSClusterFirst))
			}).Should(Succeed())
		})
	})

	Context("Leader election", func() {
		const deploymentName = "kubedns-shepherd-controller-manager"
		const leaseName = "kubedns-shepherd.io"

		It("should hand leadership over to another replica when the leader goes away", func() {
			By("scaling the controller-manager to 2 replicas")
			cmd := exec.Command("kubectl", "scale", "deployment", deploymentName, "-n", namespace, "--replicas=2")
			_, err := utils.Run(cmd)
			Expect(err).NotTo(HaveOccurred(), "Failed to scale the controller-manager")
			cmd = exec.Command("kubectl", "rollout", "status", "deployment", deploymentName,
				"-n", namespace, "--timeout=3m")
			_, err = utils.Run(cmd)
			Expect(err).NotTo(HaveOccurred(), "controller-manager replicas did not become ready")

			By("verifying one of the running replicas holds the lease")
			var leader string
			Eventually(func(g Gomega) {
				leader = leaseHolderPod(g, leaseName)
				g.Expect(controllerPodNames(g)).To(HaveLen(2))
				g.Expect(controllerPodNames(g)).To(ContainElement(leader))
			}).Should(Succeed())

			By("deleting the leader pod")
			cmd = exec.Command("kubectl", "delete", "pod", leader, "-n", namespace)
			_, err = utils.Run(cmd)
			Expect(err).NotTo(HaveOccurred(), "Failed to delete the leader pod")

			By("verifying another replica took over the lease")
			Eventually(func(g Gomega) {
				newLeader := leaseHolderPod(g, leaseName)
				g.Expect(newLeader).NotTo(Equal(leader))
				g.Expect(controllerPodNames(g)).To(ContainElement(newLeader))
				controllerPodName = newLeader
			}).Should(Succeed())
		})
	})
})

// getDNSClass returns the named DNSClass from the cluster.
func getDNSClass(name string) (*configv1alpha1.DNSClass, error) {
	output, err := utils.Run(exec.Command("kubectl", "get", "dnsclass", name, "-o", "json"))
	if err != nil {
		return nil, err
	}
	dc := &configv1alpha1.DNSClass{}
	return dc, json.Unmarshal([]byte(output), dc)
}

// dryRunPod submits a pod with server-side dry-run so it passes through the admission webhooks
// without being persisted, and returns the pod as admitted.
func dryRunPod(ns string) (*corev1.Pod, error) {
	output, err := utils.Run(exec.Command("kubectl", "run", "e2e-dns-check", "-n", ns,
		"--image=registry.k8s.io/pause:3.10", "--restart=Never", "--dry-run=server", "-o", "json"))
	if err != nil {
		return nil, err
	}
	pod := &corev1.Pod{}
	return pod, json.Unmarshal([]byte(output), pod)
}

// controllerPodNames returns the names of the controller-manager pods that are not being deleted.
func controllerPodNames(g Gomega) []string {
	cmd := exec.Command("kubectl", "get", "pods", "-l", "control-plane=controller-manager",
		"-n", namespace,
		"-o", "go-template={{ range .items }}"+
			"{{ if not .metadata.deletionTimestamp }}"+
			"{{ .metadata.name }}"+
			"{{ \"\\n\" }}{{ end }}{{ end }}",
	)
	output, err := utils.Run(cmd)
	g.Expect(err).NotTo(HaveOccurred(), "Failed to list controller-manager pods")
	return utils.GetNonEmptyLines(output)
}

// leaseHolderPod returns the pod name holding the leader election lease.
// controller-runtime sets the holder identity to "<hostname>_<uuid>" and the hostname is the pod name.
func leaseHolderPod(g Gomega, leaseName string) string {
	cmd := exec.Command("kubectl", "get", "lease", leaseName, "-n", namespace,
		"-o", "jsonpath={.spec.holderIdentity}")
	output, err := utils.Run(cmd)
	g.Expect(err).NotTo(HaveOccurred(), "Failed to get the leader election lease")
	holder, _, found := strings.Cut(output, "_")
	g.Expect(found).To(BeTrue(), "unexpected lease holder identity %q", output)
	return holder
}

// serviceAccountToken returns a token for the specified service account in the given namespace.
// It uses the Kubernetes TokenRequest API to generate a token by directly sending a request
// and parsing the resulting token from the API response.
func serviceAccountToken() (string, error) {
	const tokenRequestRawString = `{
		"apiVersion": "authentication.k8s.io/v1",
		"kind": "TokenRequest"
	}`

	By("creating temporary file to store the token request")
	secretName := fmt.Sprintf("%s-token-request", serviceAccountName)
	tokenRequestFile := filepath.Join("/tmp", secretName)
	err := os.WriteFile(tokenRequestFile, []byte(tokenRequestRawString), os.FileMode(0o644))
	if err != nil {
		return "", err
	}

	var out string
	verifyTokenCreation := func(g Gomega) {
		By("executing kubectl command to create the token")
		cmd := exec.Command("kubectl", "create", "--raw", fmt.Sprintf(
			"/api/v1/namespaces/%s/serviceaccounts/%s/token",
			namespace,
			serviceAccountName,
		), "-f", tokenRequestFile)

		output, err := cmd.CombinedOutput()
		g.Expect(err).NotTo(HaveOccurred())

		By("parsing the JSON output to extract the token")
		var token tokenRequest
		err = json.Unmarshal(output, &token)
		g.Expect(err).NotTo(HaveOccurred())

		out = token.Status.Token
	}
	Eventually(verifyTokenCreation).Should(Succeed())

	return out, err
}

// getMetricsOutput retrieves and returns the logs from the curl pod used to access the metrics endpoint.
func getMetricsOutput() (string, error) {
	By("getting the curl-metrics logs")
	cmd := exec.Command("kubectl", "logs", "curl-metrics", "-n", namespace)
	return utils.Run(cmd)
}

// tokenRequest is a simplified representation of the Kubernetes TokenRequest API response,
// containing only the token field that we need to extract.
type tokenRequest struct {
	Status struct {
		Token string `json:"token"`
	} `json:"status"`
}
