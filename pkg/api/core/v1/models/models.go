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

// Package models contains the types (mostly structures) encapsulating
// the API requests and reponses used by the communication between
// epinio client and APIserver.
// Not all of them unfortunately, the simpler ones are coded directly.
// TODO: Give even the most simple requests and responses properly
// named types.
package models

import (
	"fmt"
	"io"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/epinio/epinio/helpers"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// relativeAppPathPattern allows only simple relative path characters so values
// stay safe for staging scripts (no spaces, globs, shell metacharacters, etc.).
var relativeAppPathPattern = regexp.MustCompile(`^[a-zA-Z0-9._/-]+$`)

// Note: Meta is an extension of `ConfigurationRef` later in the file. Users of
// `ConfigurationRef` should be incrementally switched over to `Meta`.

// Meta holds the information needed to reference a resource (name and namespace), plus
// general descriptive things (creation timestamp).
type Meta struct {
	Name      string      `json:"name"`
	Namespace string      `json:"namespace,omitempty"`
	CreatedAt metav1.Time `json:"createdAt,omitempty"`
}

// MetaLite holds the information needed to reference a non-namespaced resource (name),
// plus general descriptive things (creation timestamp).
type MetaLite struct {
	Name      string      `json:"name"`
	CreatedAt metav1.Time `json:"createdAt,omitempty"`
}

type Response struct {
	Status string `json:"status"`
}

var ResponseOK = Response{"ok"}

type Request struct {
}

// ConfigurationRef references a Configuration by name and namespace
type ConfigurationRef struct {
	Meta
}

// ConfigurationResponse represents the data of a single configuration instance
type ConfigurationResponse struct {
	Meta          ConfigurationRef          `json:"meta"`
	Configuration ConfigurationShowResponse `json:"configuration"`
}

// ConfigurationResponseList represents a collection of configuration instance
type ConfigurationResponseList []ConfigurationResponse

// ConfigurationCreateRequest represents and contains the data needed to
// create a configuration instance
type ConfigurationCreateRequest struct {
	Name string            `json:"name"`
	Data map[string]string `json:"data"`
}

// NOTE: The `Update` and `Replace` requests below serve the same function, the modification and
// redeployment of an existing service with changed custom values. The two endpoint differ in the
// representation of the change and through that which user they are suitable for.
//
// `Update` takes a set of change/remove instructions and applies them to the service. This is
// suitable to the CLI, which has no knowledge of the current state of the service.
//
// `Replace` on the other hand simply provides the entire new set of keys and values to replace the
// current data with. This is suitable to the Web UI which has a local copy of the service state
// available.

// ConfigurationUpdateRequest represents and contains the data needed to
// update a configuration instance (add/change, and remove keys)
type ConfigurationUpdateRequest struct {
	Remove  []string          `json:"remove,omitempty"`
	Set     map[string]string `json:"edit,omitempty"`
	Restart *bool             `json:"restart,omitempty"`
}

// ConfigurationReplaceRequest represents and contains the data needed to
// replace a configuration instance
type ConfigurationReplaceRequest struct {
	Data    map[string]string `json:"data"`
	Restart *bool             `json:"restart,omitempty"`
}

// ConfigurationDeleteRequest represents and contains the data needed to delete a configuration
type ConfigurationDeleteRequest struct {
	Unbind bool `json:"unbind"`
}

// ConfigurationDeleteResponse represents the server's response to a successful configuration deletion
type ConfigurationDeleteResponse struct {
	BoundApps []string `json:"boundapps"`
	OperationsResponse
}

// BindRequest represents and contains the data needed to bind configurations to an application.
type BindRequest struct {
	Names []string `json:"names"`
}

// BindResponse represents the server's response to the successful binding of configurations to
// an application.
type BindResponse struct {
	WasBound []string `json:"wasbound"`
	OperationsResponse
}

// ApplicationManifest represents and contains the data of an application's manifest file,
// plus some auxiliary data never (un)marshalled. Namely, the file's location, and origin
// type tag.
type ApplicationManifest struct {
	Name          string                   `yaml:"name,omitempty"`
	Configuration ApplicationConfiguration `yaml:"configuration"`
	Self          string                   `yaml:"-"` // Hidden from yaml. The file's location.
	Origin        ApplicationOrigin        `yaml:"origin,omitempty"`
	Staging       ApplicationStage         `yaml:"staging,omitempty"`
	Namespace     string                   `yaml:"namespace,omitempty"`
}

// Build mode constants for staging.
const (
	BuildModeBuildpack  = "buildpack"
	BuildModeDockerfile = "dockerfile"
)

// ValidateBuildMode returns a canonical build mode.
// Empty defaults to buildpack. Unknown values (e.g. typos) return an error —
// they must not silently fall back to buildpack.
func ValidateBuildMode(mode string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "", BuildModeBuildpack:
		return BuildModeBuildpack, nil
	case BuildModeDockerfile:
		return BuildModeDockerfile, nil
	default:
		return "", fmt.Errorf("invalid build mode %q: must be %q or %q", mode, BuildModeBuildpack, BuildModeDockerfile)
	}
}

// NormalizeBuildMode returns a known build mode for empty/"buildpack"/"dockerfile".
// Prefer ValidateBuildMode at CLI/API boundaries so typos are rejected instead of
// being coerced to buildpack.
func NormalizeBuildMode(mode string) string {
	normalized, err := ValidateBuildMode(mode)
	if err != nil {
		// Do not map unknown values to buildpack; callers should validate first.
		return strings.ToLower(strings.TrimSpace(mode))
	}
	return normalized
}

// validateRelativeAppPath returns a cleaned relative path under application
// sources. Absolute paths, ".." segments, and unexpected characters are
// rejected so the value cannot escape /workspace/source/app or break staging
// scripts. kind is used only in error messages (e.g. "dockerfile path").
func validateRelativeAppPath(raw, kind string) (string, error) {
	trimmed := strings.TrimSpace(raw)

	// Staging runs on Linux; keep the check host-agnostic for CLI callers.
	if path.IsAbs(trimmed) || filepath.IsAbs(trimmed) ||
		(len(trimmed) >= 2 && trimmed[1] == ':') ||
		strings.HasPrefix(trimmed, `\\`) {
		return "", fmt.Errorf("invalid %s %q: absolute paths are not allowed", kind, raw)
	}

	normalized := filepath.ToSlash(trimmed)
	for _, part := range strings.Split(normalized, "/") {
		if part == ".." {
			return "", fmt.Errorf("invalid %s %q: paths must not contain '..'", kind, raw)
		}
	}

	cleaned := path.Clean(normalized)
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") || path.IsAbs(cleaned) {
		return "", fmt.Errorf("invalid %s %q: path must stay within application sources", kind, raw)
	}

	if !relativeAppPathPattern.MatchString(cleaned) {
		return "", fmt.Errorf("invalid %s %q: only letters, digits, '.', '_', '-', and '/' are allowed", kind, raw)
	}

	return cleaned, nil
}

// ValidateDockerfilePath returns a safe Dockerfile path relative to app sources.
// Empty defaults to "Dockerfile". Absolute paths, ".." segments, and unexpected
// characters are rejected so the value cannot escape /workspace/source/app or
// break the staging scripts.
func ValidateDockerfilePath(dockerfilePath string) (string, error) {
	trimmed := strings.TrimSpace(dockerfilePath)
	if trimmed == "" {
		return "Dockerfile", nil
	}
	return validateRelativeAppPath(dockerfilePath, "dockerfile path")
}

// SourcePathRoot is the sentinel value meaning "use the sources archive/repo
// root" for buildpack staging. It is kept distinct from "" so clients can
// explicitly clear a previously stored subdirectory (empty in a request means
// "leave the stored value unchanged").
const SourcePathRoot = "."

// ValidateSourcePath returns a safe application source root relative to the
// uploaded/cloned sources (for buildpack staging). Absolute paths, ".."
// segments, and unexpected characters are rejected so the value cannot escape
// /workspace/source/app.
//
// Empty input stays empty (caller did not provide a path). "." / "./" normalize
// to SourcePathRoot so an explicit reset to the sources root can be sent.
func ValidateSourcePath(sourcePath string) (string, error) {
	trimmed := strings.TrimSpace(sourcePath)
	if trimmed == "" {
		return "", nil
	}

	cleaned, err := validateRelativeAppPath(sourcePath, "source path")
	if err != nil {
		return "", err
	}
	if cleaned == "." {
		return SourcePathRoot, nil
	}
	return cleaned, nil
}

// ValidateSourcePathForBuildMode rejects a source path when staging uses
// dockerfile mode. Source path only affects buildpack staging (SOURCE_PATH).
func ValidateSourcePathForBuildMode(buildMode, sourcePath string) error {
	if sourcePath == "" {
		return nil
	}
	if NormalizeBuildMode(buildMode) != BuildModeDockerfile {
		return nil
	}
	return fmt.Errorf("source path is only supported with buildpack staging, not with build mode %q", BuildModeDockerfile)
}

// NormalizeSourcePathForStaging maps a validated source path to the value
// stored on the app CR and used as SOURCE_PATH. SourcePathRoot becomes "".
func NormalizeSourcePathForStaging(sourcePath string) string {
	if sourcePath == "" || sourcePath == SourcePathRoot {
		return ""
	}
	return sourcePath
}

// ApplicationStage is the part of the manifest holding information
// relevant to staging the application's sources.
type ApplicationStage struct {
	Builder        string `yaml:"builder,omitempty" json:"builder,omitempty"`
	BuildMode      string `yaml:"buildMode,omitempty" json:"buildMode,omitempty"`
	DockerfilePath string `yaml:"dockerfilePath,omitempty" json:"dockerfilePath,omitempty"`
	// SourcePath is the subdirectory within application sources used as the
	// buildpack app root (monorepo support). Empty means unset in a request
	// (keep stored value). Use "." (SourcePathRoot) to reset to the sources root.
	SourcePath string `yaml:"sourcePath,omitempty" json:"sourcePath,omitempty"`
}

// ApplicationConfiguration is the part of the manifest describing the configuration of the application
type ApplicationConfiguration struct {
	Instances          *int32                      `json:"instances"            yaml:"instances,omitempty"`
	Configurations     []string                    `json:"configurations"     yaml:"configurations,omitempty"`
	Environment        EnvVariableMap              `json:"environment"        yaml:"environment,omitempty"`
	EnvironmentGrouped *EnvVariableGroupedResponse `json:"environment_grouped,omitempty" yaml:"environment_grouped,omitempty"`
	ReplaceEnv         *bool                       `json:"replace_env,omitempty" yaml:"replace_env,omitempty"`
	Services           []string                    `json:"services,omitempty" yaml:"services,omitempty"`
	Routes             []string                    `json:"routes"             yaml:"routes,omitempty"`
	AppChart           string                      `json:"appchart,omitempty" yaml:"appchart,omitempty"`
	Settings           ChartValueSettings          `json:"settings,omitempty" yaml:"settings,omitempty"`
	Ignore             []string                    `json:"ignore,omitempty"   yaml:"ignore,omitempty"`
	// BoundConfigurations is read-only. It mirrors Configurations, adding the type
	// of each. It is exported into the manifest for information only: `epinio push`
	// binds from Configurations, and editing this list in a manifest has no effect.
	BoundConfigurations []BoundConfiguration `json:"bound_configurations,omitempty" yaml:"bound_configurations,omitempty"`
}

// BoundConfiguration names a configuration bound to an application, together with
// its type ("custom" or "service"), so clients can tell configurations a user made
// from ones a service created.
type BoundConfiguration struct {
	Name string `json:"name"           yaml:"name"`
	Type string `json:"type,omitempty" yaml:"type,omitempty"`
}

// ApplicationOrigin is the part of the manifest describing the origin of the application
// (sources). At most one of the fields may be specified / not empty.
type ApplicationOrigin struct {
	// Hidden from yaml. Type tag to simplify struct usage.
	// Note: we cannot hide this property from the JSON since it's used to unmarshal correctly the result of the Apps endpoint
	// @see failling test here: https://github.com/epinio/epinio/runs/4935898437?check_suite_focus=true
	// We should probably expose a more meaningful value instead of this "Kind" int
	Kind      int     `yaml:"-"`
	Container string  `yaml:"container,omitempty" json:"container,omitempty"`
	Git       *GitRef `yaml:"git,omitempty"       json:"git,omitempty"`
	Path      string  `yaml:"path,omitempty"      json:"path,omitempty"`
	Archive   bool    `yaml:"archive,omitempty"   json:"archive,omitempty"`
}

// manifest origin codes for `Kind`.
const (
	OriginNone = iota
	OriginPath
	OriginGit
	OriginContainer
)

func (o *ApplicationOrigin) String() string {
	switch o.Kind {
	case OriginPath:
		if o.Archive {
			return helpers.AbsPath(o.Path) + " (archive)"
		}
		return helpers.AbsPath(o.Path)
	case OriginGit:
		if o.Git.Revision == "" {
			if o.Git.Branch != "" {
				return fmt.Sprintf("%s on %s", o.Git.URL, o.Git.Branch)
			}
			return o.Git.URL
		}
		if o.Git.Branch != "" {
			return fmt.Sprintf("%s @ %s (on %s)", o.Git.URL, o.Git.Revision, o.Git.Branch)
		}
		return fmt.Sprintf("%s @ %s", o.Git.URL, o.Git.Revision)
	case OriginContainer:
		return o.Container
	default:
		// Nothing
	}
	return "<<undefined>>"
}

type AppPartResponse struct {
	Data          io.ReadCloser
	ContentLength int64
}

// ApplicationCreateRequest represents and contains the data needed to
// create an application (at rest), possibly with presets (configurations)
type ApplicationCreateRequest struct {
	Name          string                   `json:"name"          yaml:"name"`
	Configuration ApplicationUpdateRequest `json:"configuration" yaml:"configuration,omitempty"`
}

// ApplicationUpdateRequest represents and contains the data needed to update
// an application. Specifically to modify the number of replicas to
// run, and the configurations bound to it.
// Note: Instances is a pointer to give us a nil value separate from
// actual integers, as means of communicating `default`/`no change`.
type ApplicationUpdateRequest struct {
	Restart        *bool              `json:"restart,omitempty"`
	Instances      *int32             `json:"instances"          yaml:"instances,omitempty"`
	Configurations []string           `json:"configurations"     yaml:"configurations,omitempty"`
	Environment    EnvVariableMap     `json:"environment"        yaml:"environment,omitempty"`
	ReplaceEnv     *bool              `json:"replace_env,omitempty" yaml:"replace_env,omitempty"`
	Routes         []string           `json:"routes"             yaml:"routes,omitempty"`
	AppChart       string             `json:"appchart,omitempty" yaml:"appchart,omitempty"`
	Settings       ChartValueSettings `json:"settings,omitempty" yaml:"settings,omitempty"`
}

func NewApplicationUpdateRequest(manifest ApplicationManifest) ApplicationUpdateRequest {
	manifestConfig := manifest.Configuration
	return ApplicationUpdateRequest{
		Instances:      manifestConfig.Instances,
		Configurations: manifestConfig.Configurations,
		Environment:    manifestConfig.Environment,
		ReplaceEnv:     manifestConfig.ReplaceEnv,
		Routes:         manifestConfig.Routes,
		AppChart:       manifestConfig.AppChart,
		Settings:       manifestConfig.Settings,
	}
}

type ImportGitResponse struct {
	BlobUID  string `json:"blobuid,omitempty"`
	Branch   string `json:"branch,omitempty"`
	Revision string `json:"revision,omitempty"`
}

// UploadRequest is a multipart form

// UploadResponse represents the server's response to a successful app sources upload
type UploadResponse struct {
	BlobUID string `json:"blobuid,omitempty"`
}

// StageRequest represents and contains the data needed to stage an application
type StageRequest struct {
	App            AppRef `json:"app,omitempty"`
	BlobUID        string `json:"blobuid,omitempty"`
	BuilderImage   string `json:"builderimage,omitempty"`
	BuildMode      string `json:"buildmode,omitempty"`
	DockerfilePath string `json:"dockerfilepath,omitempty"`
	SourcePath     string `json:"sourcepath,omitempty"`
	// Origin is optional. When set (e.g. by `epinio app build`), the server
	// persists it so a later deploy-only step still knows where the sources came from.
	Origin ApplicationOrigin `json:"origin,omitempty"`
}

// StageResponse represents the server's response to a successful app staging
type StageResponse struct {
	Stage    StageRef `json:"stage,omitempty"`
	ImageURL string   `json:"image,omitempty"`
}

// DeployRequest represents and contains the data needed to deploy an application
// Note that the overall application configuration (instances, configurations, EVs) is
// already known server side, through AppCreate/AppUpdate requests.
// This request not only comes with the image to deploy, but also the
// information where the sources of that image came from.
//
// POST .../deploy is asynchronous and answers 202 with an AppOperation.
// It deploys ImageURL when set (Stage names the build that produced it).
// Otherwise it builds first: from BlobUID, from the stored blob, or by
// cloning a git Origin, then deploys the result.
type DeployRequest struct {
	App            AppRef            `json:"app,omitempty"`
	Stage          StageRef          `json:"stage,omitempty"`
	ImageURL       string            `json:"image,omitempty"`
	Origin         ApplicationOrigin `json:"origin,omitempty"`
	BlobUID        string            `json:"blobuid,omitempty"`
	BuilderImage   string            `json:"builderimage,omitempty"`
	BuildMode      string            `json:"buildmode,omitempty"`
	DockerfilePath string            `json:"dockerfilepath,omitempty"`
	SourcePath     string            `json:"sourcepath,omitempty"`
}

// Builds reports whether the deploy has to build an image first.
func (r DeployRequest) Builds() bool {
	return r.ImageURL == ""
}

// StageRequest returns the build half of the request.
func (r DeployRequest) StageRequest() StageRequest {
	return StageRequest{
		App:            r.App,
		BlobUID:        r.BlobUID,
		BuilderImage:   r.BuilderImage,
		BuildMode:      r.BuildMode,
		DockerfilePath: r.DockerfilePath,
		SourcePath:     r.SourcePath,
		Origin:         r.Origin,
	}
}

// DeployResponse represents the server's response to a successful app deployment
type DeployResponse struct {
	Routes   []string `json:"routes,omitempty"`
	Warnings []string `json:"warnings,omitempty"`
}

// OperationKind names the lifecycle action an AppOperation runs.
type OperationKind string

const (
	OperationBuild   OperationKind = "build"
	OperationDeploy  OperationKind = "deploy"
	OperationRestart OperationKind = "restart"
	OperationUpdate  OperationKind = "update"
	OperationSource  OperationKind = "source"
)

// OperationPhase is the progress of an AppOperation. The values match the
// status of the removed /deployments endpoint, so the UI keeps its labels.
type OperationPhase string

const (
	OperationPending   OperationPhase = "pending"
	OperationStaging   OperationPhase = "staging"
	OperationDeploying OperationPhase = "deploying"
	OperationSucceeded OperationPhase = "succeeded"
	OperationFailed    OperationPhase = "failed"
)

// AppOperation is one asynchronous lifecycle action on an application.
// Every lifecycle write (stage, deploy, restart, update, source patch)
// returns one with 202, and GET .../state reports the latest.
type AppOperation struct {
	ID         string         `json:"id"`
	App        AppRef         `json:"app"`
	Kind       OperationKind  `json:"kind"`
	Phase      OperationPhase `json:"phase"`
	StageID    string         `json:"stage_id,omitempty"`
	ImageURL   string         `json:"image,omitempty"`
	Error      string         `json:"error,omitempty"`
	Routes     []string       `json:"routes,omitempty"`
	Warnings   []string       `json:"warnings,omitempty"`
	StartedAt  string         `json:"startedAt,omitempty"`
	FinishedAt string         `json:"finishedAt,omitempty"`
}

// Done reports whether the operation reached a terminal phase.
func (o AppOperation) Done() bool {
	return o.Phase == OperationSucceeded || o.Phase == OperationFailed
}

// SkippedApp names an application a request could not start an operation
// for, and why (usually: another operation is already running).
type SkippedApp struct {
	App    AppRef `json:"app"`
	Reason string `json:"reason"`
}

// OperationsResponse reports the operations a request started, one per
// application it redeployed, and the applications it skipped.
type OperationsResponse struct {
	Operations []AppOperation `json:"operations,omitempty"`
	Skipped    []SkippedApp   `json:"skipped,omitempty"`
}

// Started reports whether the request started any operation.
func (r OperationsResponse) Started() bool {
	return len(r.Operations) > 0
}

// AppState is the response of GET .../applications/:app/state: the
// application's lifecycle state in one call. Status is the one field to
// read: while an operation is staging or deploying it reports that phase,
// otherwise it is the status derived from the App CR and the workload.
// Operation is nil when this server holds no record of a recent operation
// (after a restart, after the record expired, or on another replica).
type AppState struct {
	App           AppRef                   `json:"app"`
	Status        ApplicationStatus        `json:"status"`
	StatusMessage string                   `json:"statusmessage,omitempty"`
	StagingStatus ApplicationStagingStatus `json:"stagingstatus,omitempty"`
	BuildStatus   string                   `json:"buildstatus,omitempty"`
	StageID       string                   `json:"stage_id,omitempty"`
	Operation     *AppOperation            `json:"operation,omitempty"`
}

// ApplicationDeleteRequest represents and contains the data needed to delete an application
type ApplicationDeleteRequest struct {
	DeleteImage bool `json:"deleteImage"`
	// DeletePVC when true also removes application data PVCs (e.g. from
	// StatefulSet volumeClaimTemplates). Defaults to false so application data
	// is preserved unless explicitly requested. Staging PVCs (build cache and
	// source blobs) are always removed and are not governed by this flag.
	DeletePVC bool `json:"deletePVC"`
}

// ApplicationDeleteResponse represents the server's response to a successful app deletion
type ApplicationDeleteResponse struct {
	UnboundConfigurations []string `json:"unboundconfigurations"`
	Warnings              []string `json:"warnings,omitempty"`
}

// EnvMatchResponse contains the list of names for matching env variables
type EnvMatchResponse struct {
	Names []string `json:"names,omitempty"`
}

// ConfigurationShowResponse contains details about a configuration
type ConfigurationShowResponse struct {
	Username  string            `json:"user"`               // Name of user creating it
	Details   map[string]string `json:"details,omitempty"`  // Main information, key/value map
	BoundApps []string          `json:"boundapps"`          // Names of the apps using it
	Type      string            `json:"type,omitempty"`     // User or service-created configuration
	Origin    string            `json:"origin,omitempty"`   // Name of service it came from, if any
	Siblings  []string          `json:"siblings,omitempty"` // Name of other configs from same service, if any
}

// ConfigurationMatchResponse contains the list of names for matching configurations
type ConfigurationMatchResponse struct {
	Names []string `json:"names,omitempty"`
}

// InfoResponse contains information about Epinio and its components
type InfoResponse struct {
	Version             string `json:"version,omitempty"`
	KubeVersion         string `json:"kube_version,omitempty"`
	Platform            string `json:"platform,omitempty"`
	DefaultBuilderImage string `json:"default_builder_image,omitempty"`
	OIDCEnabled         bool   `json:"oidc_enabled,omitempty"`
}

// MeResponse contains information about the current authenticated user
type MeResponse struct {
	User       string   `json:"user,omitempty"`
	Roles      []Role   `json:"roles,omitempty"`
	Namespaces []string `json:"namespaces,omitempty"`
	Gitconfigs []string `json:"gitconfigs,omitempty"`
}

type Role struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Namespace string   `json:"namespace"`
	Default   bool     `json:"default"`
	Actions   []string `json:"actions,omitempty"`
}

// AuthTokenResponse contains an auth token
type AuthTokenResponse struct {
	Token string `json:"token,omitempty"`
}

// LoginRequest is the body of POST /api/v1/auth/login. The endpoint also accepts
// the same fields form-encoded.
type LoginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// LoginResponse is returned by POST /api/v1/auth/login on success. The session
// (EPINIO_SESSION) and CSRF (EPINIO_CSRF) cookies are set on the response.
type LoginResponse struct {
	User string `json:"user"`
}

// LogoutResponse is returned by POST /api/v1/auth/logout.
// It clears the session, CSRF and OIDC flow cookies.
type LogoutResponse struct {
	Status string `json:"status"`
}

// NamespaceCreateRequest contains the name of the namespace that should be created
type NamespaceCreateRequest struct {
	Name string `json:"name,omitempty"`
}

// NamespacesMatchResponse contains the list of names for matching namespaces
type NamespacesMatchResponse struct {
	Names []string `json:"names,omitempty"`
}

// ConfigurationAppsResponse returns a list of apps per configuration
type ConfigurationAppsResponse struct {
	AppsOf map[string]AppList `json:"apps_of,omitempty"`
}

// AppChart nearly matches github.com/epinio/application/api/v1 AppChartSpec
// Reason for existence: Do not expose the internal CRD struct in the API.
//
// Differences:
//   - Field `Values` is not made public here. It contains server-internal information the
//     user has no need for.
type AppChart struct {
	Meta             MetaLite                `json:"meta,omitempty"`
	Description      string                  `json:"description,omitempty"`
	ShortDescription string                  `json:"short_description,omitempty"`
	HelmChart        string                  `json:"helm_chart,omitempty"`
	HelmRepo         string                  `json:"helm_repo,omitempty"`
	Settings         map[string]ChartSetting `json:"settings,omitempty"`
}

type AppChartCreateRequest struct {
	Name             string                  `json:"name,omitempty"`
	Description      string                  `json:"description,omitempty"`
	ShortDescription string                  `json:"short_description,omitempty"`
	HelmChart        string                  `json:"helm_chart,omitempty"`
	HelmRepo         string                  `json:"helm_repo,omitempty"`
	Settings         map[string]ChartSetting `json:"settings,omitempty"`
	Values           map[string]string       `json:"values,omitempty"`
}

// AppChartPushResponse is the server's response to a successful push of a chart archive. It
// names the application chart created for the pushed chart, and where the chart was stored.
type AppChartPushResponse struct {
	Name      string `json:"name,omitempty"`
	HelmChart string `json:"helm_chart,omitempty"`
	HelmRepo  string `json:"helm_repo,omitempty"`
}

type AppChartUpdateRequest struct {
	Description      string                  `json:"description,omitempty"`
	ShortDescription string                  `json:"short_description,omitempty"`
	HelmChart        string                  `json:"helm_chart,omitempty"`
	HelmRepo         string                  `json:"helm_repo,omitempty"`
	Settings         map[string]ChartSetting `json:"settings,omitempty"`
	Values           map[string]string       `json:"values,omitempty"`
}

type AppChartFull struct {
	AppChart
	Values    map[string]string `json:"values,omitempty"`
	BoundApps bool              `json:"bound_apps,omitempty"`
}

// ChartSetting matches github.com/epinio/application/api/v1 ChartSetting
// Reason for existence: Do not expose the internal CRD struct in the API.
type ChartSetting struct {
	// Type of the setting (string, bool, number, or integer)
	Type string `json:"type"`

	// Minimal allowed value, for number, integer
	Minimum string `json:"minimum,omitempty"`

	// Maximal allowed value, for number, integer
	Maximum string `json:"maximum,omitempty"`

	// Enumeration of allowed values, for types string, number, integer
	Enum []string `json:"enum,omitempty"`

	// Presence of an enum for number and integer overrides the min/max
	// specifications
}

// AppChartList is a collection of app charts
type AppChartList []AppChartFull

// ChartMatchResponse contains the list of names for matching application charts
type ChartMatchResponse struct {
	Names []string `json:"names,omitempty"`
}

// BuilderImage is the REST DTO for the BuilderImage CRD
// (application.epinio.io/v1, kind BuilderImage). The CRD shape is intentionally
// not re-exported here — we keep a domain wrapper so CRD revisions do not
// become breaking client changes.
type BuilderImage struct {
	Meta             MetaLite `json:"meta,omitempty"`
	Image            string   `json:"image,omitempty"`
	Description      string   `json:"description,omitempty"`
	ShortDescription string   `json:"short_description,omitempty"`
	// Default reports whether this builder image is the cluster default.
	// Read-only: it is set as operator policy (helm seed / kubectl), never
	// through the create or update API.
	Default bool `json:"default"`
	// BoundApps reports whether at least one application is currently staged
	// with this builder image. Read-only, computed from live app resources.
	BoundApps bool `json:"bound_apps,omitempty"`
}

// BuilderImageRequest is the unstructured-friendly wrapper used when creating
// a BuilderImage CR.
type BuilderImageRequest struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec BuilderImageCreateRequest `json:"spec,omitempty"`
}

// BuilderImageCreateRequest carries the fields a client supplies when creating
// a builder image. Name is required and lands in metadata.name; the remainder
// land under spec.
type BuilderImageCreateRequest struct {
	Name             string `json:"name,omitempty"`
	Image            string `json:"image,omitempty"`
	Description      string `json:"description,omitempty"`
	ShortDescription string `json:"short_description,omitempty"`
}

// BuilderImageUpdateRequest carries optional field updates. Empty fields are
// ignored — name is taken from the URL, not the body.
type BuilderImageUpdateRequest struct {
	Image            string `json:"image,omitempty"`
	Description      string `json:"description,omitempty"`
	ShortDescription string `json:"short_description,omitempty"`
}

// BuilderImageList is a collection of builder images
type BuilderImageList []BuilderImage

// BuilderImageMatchResponse contains the list of names for matching builder images
type BuilderImageMatchResponse struct {
	Names []string `json:"names,omitempty"`
}

// ExportregistriesListResponse contains the list of all known export registries
type ExportregistriesListResponse []ExportregistryResponse

// ExportregistryResponse contains the information for a single known export registry
type ExportregistryResponse struct {
	Name string `json:"name,omitempty"`
	URL  string `json:"url,omitempty"`
}

// ExportregistriesMatchResponse contains the list of names for matching export registries
type ExportregistriesMatchResponse struct {
	Names []string `json:"names,omitempty"`
}

type AppExportRequest struct {
	Destination  string `json:"destination,omitempty"`
	ImageName    string `json:"image-name,omitempty"`
	ChartName    string `json:"chart-name,omitempty"`
	ImageTag     string `json:"image-tag,omitempty"`
	ChartVersion string `json:"chart-version,omitempty"`
}
