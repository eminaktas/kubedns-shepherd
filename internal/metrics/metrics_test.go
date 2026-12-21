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

package metrics

import (
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus/testutil"
)

func TestRecordAndForgetDNSClass(t *testing.T) {
	const name = "test-dnsclass"

	RecordDNSClass(name, "None", false)
	expected := `
# HELP kubedns_shepherd_dnsclass_info Information about a DNSClass. The value is always 1.
# TYPE kubedns_shepherd_dnsclass_info gauge
kubedns_shepherd_dnsclass_info{dns_policy="None",dnsclass="test-dnsclass"} 1
# HELP kubedns_shepherd_dnsclass_ready Whether a DNSClass is ready (1) or not (0).
# TYPE kubedns_shepherd_dnsclass_ready gauge
kubedns_shepherd_dnsclass_ready{dnsclass="test-dnsclass"} 0
`
	if err := testutil.CollectAndCompare(DNSClassInfo, strings.NewReader(expected), "kubedns_shepherd_dnsclass_info"); err != nil {
		t.Fatal(err)
	}
	if err := testutil.CollectAndCompare(DNSClassReady, strings.NewReader(expected), "kubedns_shepherd_dnsclass_ready"); err != nil {
		t.Fatal(err)
	}

	// A changed DNS policy must replace the info series, not add a second one.
	RecordDNSClass(name, "ClusterFirst", true)
	expected = `
# HELP kubedns_shepherd_dnsclass_info Information about a DNSClass. The value is always 1.
# TYPE kubedns_shepherd_dnsclass_info gauge
kubedns_shepherd_dnsclass_info{dns_policy="ClusterFirst",dnsclass="test-dnsclass"} 1
# HELP kubedns_shepherd_dnsclass_ready Whether a DNSClass is ready (1) or not (0).
# TYPE kubedns_shepherd_dnsclass_ready gauge
kubedns_shepherd_dnsclass_ready{dnsclass="test-dnsclass"} 1
`
	if err := testutil.CollectAndCompare(DNSClassInfo, strings.NewReader(expected), "kubedns_shepherd_dnsclass_info"); err != nil {
		t.Fatal(err)
	}
	if err := testutil.CollectAndCompare(DNSClassReady, strings.NewReader(expected), "kubedns_shepherd_dnsclass_ready"); err != nil {
		t.Fatal(err)
	}

	ForgetDNSClass(name)
	if n := testutil.CollectAndCount(DNSClassInfo) + testutil.CollectAndCount(DNSClassReady); n != 0 {
		t.Fatalf("expected no series after ForgetDNSClass, got %d", n)
	}
}
