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
	stderrors "errors"
	"strings"

	"github.com/epinio/epinio/helpers"
	"github.com/epinio/epinio/helpers/kubernetes"
	"github.com/epinio/epinio/internal/api/v1/response"
	"github.com/epinio/epinio/pkg/api/core/v1/errors"
	"github.com/epinio/epinio/pkg/api/core/v1/models"
	"github.com/gin-gonic/gin"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	metricsv1beta1 "k8s.io/metrics/pkg/apis/metrics/v1beta1"
	metricsclient "k8s.io/metrics/pkg/client/clientset/versioned"
)

// Nodes returns live node CPU and memory usage when the cluster Metrics API
// is available. Missing metrics are a normal cluster state, not a server error.
func Nodes(c *gin.Context) errors.APIErrors {
	ctx := c.Request.Context()

	cluster, err := kubernetes.GetCluster(ctx)
	if err != nil {
		return errors.InternalError(err)
	}

	metricsClient, err := metricsclient.NewForConfig(cluster.RestConfig)
	if err != nil {
		return errors.InternalError(err)
	}

	nodeMetrics, err := metricsClient.MetricsV1beta1().NodeMetricses().List(ctx, metav1.ListOptions{})
	if err != nil {
		if MetricsUnavailable(err) {
			helpers.Logger.Infow("node metrics not available", "error", err.Error())
			response.OKReturn(c, UnavailableResponse())
			return nil
		}

		return errors.InternalError(err)
	}

	response.OKReturn(c, BuildResponse(nodeMetrics.Items))
	return nil
}

// UnavailableResponse is the payload used when node metrics cannot be read
// because the Metrics API is not installed or not serving data.
func UnavailableResponse() models.NodeMetricsResponse {
	return models.NodeMetricsResponse{
		Available: false,
		Items:     []models.NodeMetric{},
	}
}

// BuildResponse maps Metrics API node usage into the public response.
// Order is preserved so the first item remains the first Metrics API node.
func BuildResponse(items []metricsv1beta1.NodeMetrics) models.NodeMetricsResponse {
	out := make([]models.NodeMetric, 0, len(items))

	for _, item := range items {
		cpu := ""
		memory := ""

		if quantity, ok := item.Usage[corev1.ResourceCPU]; ok {
			cpu = quantity.String()
		}
		if quantity, ok := item.Usage[corev1.ResourceMemory]; ok {
			memory = quantity.String()
		}

		out = append(out, models.NodeMetric{
			Name: item.Name,
			Usage: models.NodeMetricUsage{
				CPU:    cpu,
				Memory: memory,
			},
		})
	}

	return models.NodeMetricsResponse{
		Available: true,
		Items:     out,
	}
}

// MetricsUnavailable reports whether the error means the cluster has no usable
// Metrics API. Authorization failures from the Epinio service account are not
// treated as "metrics not installed".
func MetricsUnavailable(err error) bool {
	if err == nil {
		return false
	}

	if apierrors.IsNotFound(err) || apierrors.IsServiceUnavailable(err) {
		return true
	}

	var status apierrors.APIStatus
	if stderrors.As(err, &status) {
		code := status.Status().Code
		if code == 404 || code == 503 {
			return true
		}
	}

	message := strings.ToLower(err.Error())
	return strings.Contains(message, "could not find the requested resource") ||
		strings.Contains(message, "metrics not available yet") ||
		strings.Contains(message, "no metrics known")
}
