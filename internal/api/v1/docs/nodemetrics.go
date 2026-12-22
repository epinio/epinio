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

package docs

import "github.com/epinio/epinio/pkg/api/core/v1/models"

// Node Metrics

// swagger:route GET /metrics/nodes Metrics NodeMetrics
// Return live node CPU and memory usage when the cluster Metrics API is available.
// The endpoint is restricted to admin users. If metrics-server is not installed,
// the response is successful with available=false and an empty item list.
// responses:
//   200: NodeMetricsResponse
//   403: ErrorResponse

// swagger:response NodeMetricsResponse
type NodeMetricsResponse struct {
	// in: body
	Body models.NodeMetricsResponse
}
