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

package helmchart

import "github.com/spf13/viper"

const (
	S3ConnectionDetailsSecretName = "epinio-s3-connection-details" // nolint:gosec // Not credentials
	EpinioCertificateName         = "epinio"
	EpinioStageDownload           = "download"
	EpinioStageUnpack             = "unpack"
	EpinioStageBuild              = "build"
	EpinioStageDockerfileBuild    = "dockerfile-build"
	// EpinioStageScripts is the base staging-scripts ConfigMap. When no
	// builder-specific overlay matches, its scripts are used. It is not an
	// image allowlist — stage requests only accept admin-defined BuilderImages.
	EpinioStageScripts = "epinio-stage-scripts"
)

func Namespace() string {
	return viper.GetString("namespace")
}
