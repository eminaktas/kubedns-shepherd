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

// Package metrics defines the custom Prometheus metrics exposed by kubedns-shepherd.
// They are registered with the controller-runtime registry and served on the manager's metrics endpoint.
package metrics

import (
	"github.com/prometheus/client_golang/prometheus"
	"sigs.k8s.io/controller-runtime/pkg/metrics"
)

// labelDNSClass is the label that carries the DNSClass name.
const labelDNSClass = "dnsclass"

// Results recorded by PodMutations.
const (
	ResultMutated      = "mutated"
	ResultDecodeError  = "decode_error"
	ResultLookupError  = "lookup_error"
	ResultNoMatch      = "no_match"
	ResultNotReady     = "not_ready"
	ResultConfigError  = "config_error"
	ResultMarshalError = "marshal_error"
)

var (
	// PodMutations counts Pod admission requests handled by the Pod mutating webhook.
	PodMutations = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "kubedns_shepherd_pod_mutations_total",
		Help: "Total number of Pod admission requests handled by the Pod mutating webhook, by DNSClass and result.",
	}, []string{labelDNSClass, "result"})

	// DNSClassInfo lists the known DNSClasses; the value is always 1.
	DNSClassInfo = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "kubedns_shepherd_dnsclass_info",
		Help: "Information about a DNSClass. The value is always 1.",
	}, []string{labelDNSClass, "dns_policy"})

	// DNSClassReady reports whether a DNSClass is ready to be applied to Pods.
	DNSClassReady = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "kubedns_shepherd_dnsclass_ready",
		Help: "Whether a DNSClass is ready (1) or not (0).",
	}, []string{labelDNSClass})
)

func init() {
	metrics.Registry.MustRegister(PodMutations, DNSClassInfo, DNSClassReady)
}

// RecordDNSClass sets the info and ready metrics of a DNSClass.
func RecordDNSClass(name, dnsPolicy string, ready bool) {
	// Drop the old series so a changed dns_policy does not leave a stale one behind.
	DNSClassInfo.DeletePartialMatch(prometheus.Labels{labelDNSClass: name})
	DNSClassInfo.WithLabelValues(name, dnsPolicy).Set(1)

	value := 0.0
	if ready {
		value = 1
	}
	DNSClassReady.WithLabelValues(name).Set(value)
}

// ForgetDNSClass removes every metric series of a deleted DNSClass.
func ForgetDNSClass(name string) {
	DNSClassInfo.DeletePartialMatch(prometheus.Labels{labelDNSClass: name})
	DNSClassReady.DeleteLabelValues(name)
}
