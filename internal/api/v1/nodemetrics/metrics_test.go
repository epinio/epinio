// Copyright © 2021 - 2026 KRUMWARE LLC
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//     http://www.apache.org/licenses/LICENSE-2.0
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package nodemetrics

import (
	"errors"
	"testing"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	metricsv1beta1 "k8s.io/metrics/pkg/apis/metrics/v1beta1"
)

func TestBuildResponseKeepsMetricsAPIOrder(t *testing.T) {
	items := []metricsv1beta1.NodeMetrics{
		{
			ObjectMeta: metav1.ObjectMeta{Name: "node-b"},
			Usage: corev1.ResourceList{
				corev1.ResourceCPU:    resource.MustParse("250m"),
				corev1.ResourceMemory: resource.MustParse("128Mi"),
			},
		},
		{
			ObjectMeta: metav1.ObjectMeta{Name: "node-a"},
			Usage: corev1.ResourceList{
				corev1.ResourceCPU:    resource.MustParse("100m"),
				corev1.ResourceMemory: resource.MustParse("64Mi"),
			},
		},
	}

	got := BuildResponse(items)

	if !got.Available {
		t.Fatalf("expected metrics to be available")
	}
	if len(got.Items) != 2 {
		t.Fatalf("expected 2 items, got %d", len(got.Items))
	}
	if got.Items[0].Name != "node-b" {
		t.Fatalf("expected first node to stay node-b, got %s", got.Items[0].Name)
	}
	if got.Items[0].Usage.CPU != "250m" {
		t.Fatalf("expected first node cpu 250m, got %s", got.Items[0].Usage.CPU)
	}
	if got.Items[0].Usage.Memory != "128Mi" {
		t.Fatalf("expected first node memory 128Mi, got %s", got.Items[0].Usage.Memory)
	}
}

func TestBuildResponseEmptyItemsStayAvailable(t *testing.T) {
	got := BuildResponse(nil)

	if !got.Available {
		t.Fatalf("expected an empty metrics list to stay available")
	}
	if got.Items == nil {
		t.Fatalf("expected items to be an empty list, not null")
	}
	if len(got.Items) != 0 {
		t.Fatalf("expected no items, got %d", len(got.Items))
	}
}

func TestBuildResponseMissingUsageBecomesEmpty(t *testing.T) {
	got := BuildResponse([]metricsv1beta1.NodeMetrics{
		{ObjectMeta: metav1.ObjectMeta{Name: "node-a"}},
	})

	if len(got.Items) != 1 {
		t.Fatalf("expected 1 item, got %d", len(got.Items))
	}
	if got.Items[0].Usage.CPU != "" || got.Items[0].Usage.Memory != "" {
		t.Fatalf("expected missing usage to stay empty, got cpu=%q memory=%q", got.Items[0].Usage.CPU, got.Items[0].Usage.Memory)
	}
}

func TestUnavailableResponse(t *testing.T) {
	got := UnavailableResponse()

	if got.Available {
		t.Fatalf("expected available=false")
	}
	if got.Items == nil {
		t.Fatalf("expected items to be an empty list, not null")
	}
	if len(got.Items) != 0 {
		t.Fatalf("expected no items, got %d", len(got.Items))
	}
}

func TestMetricsUnavailable(t *testing.T) {
	groupResource := schema.GroupResource{Group: "metrics.k8s.io", Resource: "nodes"}

	cases := []struct {
		name string
		err  error
		want bool
	}{
		{name: "nil", err: nil, want: false},
		{name: "not found", err: apierrors.NewNotFound(groupResource, "nodes"), want: true},
		{name: "service unavailable", err: apierrors.NewServiceUnavailable("metrics not available yet"), want: true},
		{name: "discovery miss", err: errors.New("the server could not find the requested resource"), want: true},
		{name: "forbidden is not unavailable", err: apierrors.NewForbidden(groupResource, "nodes", errors.New("denied")), want: false},
		{name: "generic failure", err: errors.New("connection reset"), want: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := MetricsUnavailable(tc.err); got != tc.want {
				t.Fatalf("MetricsUnavailable() = %v, want %v", got, tc.want)
			}
		})
	}
}
