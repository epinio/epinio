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

package models

// NodeMetricUsage is the current CPU and memory usage of one node.
// Values use Kubernetes quantity strings, for example "250m" and "128974848".
type NodeMetricUsage struct {
	CPU    string `json:"cpu"`
	Memory string `json:"memory"`
}

// NodeMetric is one node's live usage from the Kubernetes Metrics API.
type NodeMetric struct {
	Name  string          `json:"name"`
	Usage NodeMetricUsage `json:"usage"`
}

// NodeMetricsResponse is returned by GET /metrics/nodes.
// Available is false when the cluster has no metrics API, for example when
// metrics-server is not installed. Items keeps Metrics API order so callers
// can keep using the first node, matching the previous dashboard behavior.
type NodeMetricsResponse struct {
	Available bool         `json:"available"`
	Items     []NodeMetric `json:"items"`
}
