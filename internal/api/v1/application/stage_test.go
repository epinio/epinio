package application

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/epinio/epinio/helpers/kubernetes"
	"github.com/epinio/epinio/internal/helmchart"
	"github.com/epinio/epinio/internal/testfakes/k8sdynamic/k8sdynamicfakes"
	"github.com/epinio/epinio/pkg/api/core/v1/models"
	"github.com/spf13/viper"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	k8sapierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	k8sfake "k8s.io/client-go/kubernetes/fake"
	restclient "k8s.io/client-go/rest"
)

func TestJobDoneStateSuccess(t *testing.T) {
	job := batchv1.Job{
		Status: batchv1.JobStatus{
			Conditions: []batchv1.JobCondition{
				{Type: batchv1.JobComplete, Status: corev1.ConditionTrue},
			},
		},
	}

	done, success := jobDoneState([]batchv1.Job{job})
	if !done || !success {
		t.Fatalf("expected done=true, success=true got done=%v success=%v", done, success)
	}
}

func TestJobDoneStateFailure(t *testing.T) {
	job := batchv1.Job{
		Status: batchv1.JobStatus{
			Conditions: []batchv1.JobCondition{
				{Type: batchv1.JobFailed, Status: corev1.ConditionTrue},
			},
		},
	}

	done, success := jobDoneState([]batchv1.Job{job})
	if !done || success {
		t.Fatalf("expected done=true, success=false got done=%v success=%v", done, success)
	}
}

func TestJobDoneStatePending(t *testing.T) {
	job := batchv1.Job{}

	done, success := jobDoneState([]batchv1.Job{job})
	if done || success {
		t.Fatalf("expected done=false, success=false got done=%v success=%v", done, success)
	}
}

func gitStageRequest(blobUID, url string) models.StageRequest {
	return models.StageRequest{
		App:     models.NewAppRef("app", "ns"),
		BlobUID: blobUID,
		Origin: models.ApplicationOrigin{
			Kind: models.OriginGit,
			Git:  &models.GitRef{URL: url, Revision: "main"},
		},
	}
}

func TestValidateStageRequestOrigin(t *testing.T) {
	cases := []struct {
		name    string
		req     models.StageRequest
		wantErr bool
	}{
		{
			"uploaded blob skips the check",
			gitStageRequest("blob", ""),
			false,
		},
		{"no origin", models.StageRequest{}, false},
		{
			"valid git url",
			gitStageRequest("", "https://github.com/epinio/x"),
			false,
		},
		{"empty git url", gitStageRequest("", ""), true},
		{
			"url without scheme",
			gitStageRequest("", "github.com/epinio/x"),
			true,
		},
		{
			"git origin without repository",
			models.StageRequest{
				Origin: models.ApplicationOrigin{Kind: models.OriginGit},
			},
			true,
		},
	}

	for _, tc := range cases {
		err := validateStageRequestOrigin(tc.req)
		if (err != nil) != tc.wantErr {
			t.Errorf(
				"%s: got error %v, want error %v",
				tc.name,
				err,
				tc.wantErr,
			)
		}
	}
}

func appWithGitOrigin(url string) *unstructured.Unstructured {
	return &unstructured.Unstructured{Object: map[string]any{
		"spec": map[string]any{
			"origin": map[string]any{
				"git": map[string]any{"repository": url},
			},
		},
	}}
}

func TestSourceOriginPrefersTheRequest(t *testing.T) {
	req := gitStageRequest("", "https://example.com/new.git")
	app := appWithGitOrigin("https://example.com/stored.git")

	origin, err := sourceOrigin(req, app)
	if err != nil {
		t.Fatal(err)
	}
	if origin.Git.URL != "https://example.com/new.git" {
		t.Fatalf("expected the request origin, got %q", origin.Git.URL)
	}
}

func TestSourceOriginFallsBackToTheStoredOrigin(t *testing.T) {
	app := appWithGitOrigin("https://example.com/stored.git")

	origin, err := sourceOrigin(models.StageRequest{}, app)
	if err != nil {
		t.Fatal(err)
	}
	if origin.Git == nil || origin.Git.URL != "https://example.com/stored.git" {
		t.Fatalf("expected the stored origin, got %+v", origin.Git)
	}
}

// originPatches serves the App CR PATCH endpoint and records each body.
func originPatches(t *testing.T) (*kubernetes.Cluster, *[][]byte) {
	t.Helper()
	var bodies [][]byte
	srv := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)
			bodies = append(bodies, body)
			w.Header().Set("Content-Type", "application/json")
			response := `{"apiVersion":"application.epinio.io/v1",` +
				`"kind":"App","metadata":{"name":"app","namespace":"ns"}}`
			_, _ = w.Write([]byte(response))
		},
	))
	t.Cleanup(srv.Close)

	return &kubernetes.Cluster{
		RestConfig: &restclient.Config{Host: srv.URL},
	}, &bodies
}

func patchedGit(t *testing.T, body []byte) models.GitRef {
	t.Helper()
	var ops []struct {
		Path  string                   `json:"path"`
		Value models.ApplicationOrigin `json:"value"`
	}
	if err := json.Unmarshal(body, &ops); err != nil {
		t.Fatal(err)
	}
	if len(ops) != 1 || ops[0].Path != "/spec/origin" ||
		ops[0].Value.Git == nil {
		t.Fatalf("unexpected origin patch: %s", body)
	}
	return *ops[0].Value.Git
}

func TestRecordClonedRevisionStampsTheCommit(t *testing.T) {
	cluster, bodies := originPatches(t)
	req := gitStageRequest("", "https://example.com/app.git")
	cloned := &models.GitRef{Branch: "main", Revision: "abc123"}

	if err := recordClonedRevision(
		context.Background(),
		cluster,
		req,
		cloned,
	); err != nil {
		t.Fatal(err)
	}

	if len(*bodies) != 1 {
		t.Fatalf("expected one patch, got %d", len(*bodies))
	}
	git := patchedGit(t, (*bodies)[0])
	if git.Revision != "abc123" || git.Branch != "main" ||
		git.URL != "https://example.com/app.git" {
		t.Fatalf("unexpected stamped origin: %+v", git)
	}
	if req.Origin.Git.Revision != "main" {
		t.Fatal("the request's origin was modified in place")
	}
}

func TestRecordClonedRevisionKeepsTheRequestedBranch(t *testing.T) {
	cluster, bodies := originPatches(t)
	req := gitStageRequest("", "https://example.com/app.git")
	req.Origin.Git.Branch = "release"
	cloned := &models.GitRef{Branch: "other", Revision: "abc123"}

	if err := recordClonedRevision(
		context.Background(),
		cluster,
		req,
		cloned,
	); err != nil {
		t.Fatal(err)
	}

	if git := patchedGit(t, (*bodies)[0]); git.Branch != "release" {
		t.Fatalf("expected branch release, got %q", git.Branch)
	}
}

func TestRecordClonedRevisionSkipsWithoutAClone(t *testing.T) {
	cluster, bodies := originPatches(t)

	cases := []struct {
		name   string
		req    models.StageRequest
		cloned *models.GitRef
	}{
		{"no clone", gitStageRequest("", "https://example.com/a.git"), nil},
		{
			"clone from the stored origin",
			models.StageRequest{},
			&models.GitRef{Revision: "abc123"},
		},
	}

	for _, tc := range cases {
		if err := recordClonedRevision(
			context.Background(),
			cluster,
			tc.req,
			tc.cloned,
		); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
	}

	if len(*bodies) != 0 {
		t.Fatalf("expected no patches, got %d", len(*bodies))
	}
}

// TestStagingJobDoesNotAutomountServiceAccountToken ensures staging pods never
// receive a ServiceAccount API token. Untrusted build code (custom builder /
// Dockerfile) must not inherit the Epinio server (or any other) control-plane
// identity.
func TestStagingJobDoesNotAutomountServiceAccountToken(t *testing.T) {
	job, _ := newJobRun(stageParam{
		AppRef:  models.NewAppRef("app", "workspace"),
		Stage:   models.NewStage("stage-id"),
		Scripts: "epinio-stage-scripts",
		HelmValues: HelmValuesMap{
			ServiceAccountName: "epinio-server",
		},
	})

	automount := job.Spec.Template.Spec.AutomountServiceAccountToken
	if automount == nil || *automount {
		t.Fatalf("staging jobs must not automount service account tokens, got %v", automount)
	}
}

func builderImageCR(name, image string) unstructured.Unstructured {
	return unstructured.Unstructured{
		Object: map[string]interface{}{
			"metadata": map[string]interface{}{"name": name},
			"spec": map[string]interface{}{
				"image": image,
			},
		},
	}
}

func builderImageFakes(
	items []unstructured.Unstructured,
	listErr error,
) (*k8sdynamicfakes.FakeNamespaceableResourceInterface, *k8sdynamicfakes.FakeResourceInterface) {
	fakeRI := &k8sdynamicfakes.FakeResourceInterface{}
	fakeNS := &k8sdynamicfakes.FakeNamespaceableResourceInterface{}
	fakeNS.NamespaceReturns(fakeRI)
	if listErr != nil {
		fakeRI.ListReturns(nil, listErr)
	} else {
		fakeRI.ListReturns(&unstructured.UnstructuredList{Items: items}, nil)
	}
	return fakeNS, fakeRI
}

func TestEnsureBuilderImageAllowed(t *testing.T) {
	ctx := context.Background()
	prevDefault := viper.GetString("default-builder-image")
	t.Cleanup(func() { viper.Set("default-builder-image", prevDefault) })
	viper.Set("default-builder-image", "paketo:jammy")

	t.Run("rejects empty image", func(t *testing.T) {
		fakeNS, _ := builderImageFakes(nil, nil)
		err := ensureBuilderImageAllowed(ctx, fakeNS, "")
		if err == nil || err.FirstStatus() != http.StatusBadRequest {
			t.Fatalf("expected 400 for empty image, got %v", err)
		}
	})

	t.Run("allows registered BuilderImage", func(t *testing.T) {
		fakeNS, _ := builderImageFakes([]unstructured.Unstructured{
			builderImageCR("standard", "paketo:jammy"),
			builderImageCR("alpha", "alpha:1.0"),
		}, nil)
		if err := ensureBuilderImageAllowed(ctx, fakeNS, "alpha:1.0"); err != nil {
			t.Fatalf("expected allow for registered image, got %v", err)
		}
	})

	t.Run("rejects freeform unregistered image", func(t *testing.T) {
		fakeNS, _ := builderImageFakes([]unstructured.Unstructured{
			builderImageCR("standard", "paketo:jammy"),
		}, nil)
		err := ensureBuilderImageAllowed(ctx, fakeNS, "evil.example/builder:latest")
		if err == nil || err.FirstStatus() != http.StatusBadRequest {
			t.Fatalf("expected 400 for freeform image, got %v", err)
		}
		if !strings.Contains(err.Errors()[0].Title, "not registered") {
			t.Fatalf("expected not-registered message, got %q", err.Errors()[0].Title)
		}
	})

	t.Run("allows operator default when not in CR list", func(t *testing.T) {
		fakeNS, _ := builderImageFakes(nil, nil)
		if err := ensureBuilderImageAllowed(ctx, fakeNS, "paketo:jammy"); err != nil {
			t.Fatalf("expected allow for DEFAULT_BUILDER_IMAGE, got %v", err)
		}
	})

	t.Run("forbidden list allows only operator default", func(t *testing.T) {
		forbidden := k8sapierrors.NewForbidden(
			schema.GroupResource{
				Group:    "application.epinio.io",
				Resource: "builderimages",
			},
			"list",
			errors.New("no rights"),
		)
		fakeNS, _ := builderImageFakes(nil, forbidden)

		if err := ensureBuilderImageAllowed(ctx, fakeNS, "paketo:jammy"); err != nil {
			t.Fatalf("expected allow for default under forbidden, got %v", err)
		}

		err := ensureBuilderImageAllowed(ctx, fakeNS, "evil.example/builder:latest")
		if err == nil || err.FirstStatus() != http.StatusBadRequest {
			t.Fatalf("expected 400 for freeform under forbidden, got %v", err)
		}
		if !strings.Contains(err.Errors()[0].Title, "not permitted") {
			t.Fatalf("expected not-permitted message, got %q", err.Errors()[0].Title)
		}
	})

	t.Run("propagates unexpected list errors", func(t *testing.T) {
		fakeNS, _ := builderImageFakes(nil, errors.New("boom"))
		err := ensureBuilderImageAllowed(ctx, fakeNS, "paketo:jammy")
		if err == nil || err.FirstStatus() != http.StatusInternalServerError {
			t.Fatalf("expected 500 for list failure, got %v", err)
		}
	})
}

func stagingScriptsConfigMap(name, namespace, builder string) *corev1.ConfigMap {
	return &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: namespace,
			Labels: map[string]string{
				"app.kubernetes.io/component": "epinio-staging",
			},
		},
		Data: map[string]string{
			"builder":       builder,
			"userID":        "1000",
			"groupID":       "1000",
			"env":           "{}",
			"downloadImage": "download:1",
			"unpackImage":   "unpack:1",
		},
	}
}

func TestDetermineStagingScripts(t *testing.T) {
	ctx := context.Background()
	ns := "epinio"

	t.Run("matches concrete builder pattern", func(t *testing.T) {
		cluster := &kubernetes.Cluster{
			Kubectl: k8sfake.NewSimpleClientset(
				stagingScriptsConfigMap(helmchart.EpinioStageScripts, ns, "paketo*"),
				stagingScriptsConfigMap("custom-scripts", ns, "custom.example/*"),
			),
		}

		cfg, err := DetermineStagingScripts(ctx, cluster, ns, "custom.example/builder:1")
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Name != "custom-scripts" {
			t.Fatalf("expected custom-scripts match, got %q", cfg.Name)
		}
	})

	t.Run("skips wildcard matcher and uses named fallback", func(t *testing.T) {
		// Historical chart shipped builder:"*" on the base ConfigMap. That
		// must not act as a catch-all allow; it only remains the fallback
		// when nothing else matches.
		base := stagingScriptsConfigMap(helmchart.EpinioStageScripts, ns, "*")
		cluster := &kubernetes.Cluster{
			Kubectl: k8sfake.NewSimpleClientset(base),
		}

		cfg, err := DetermineStagingScripts(
			ctx,
			cluster,
			ns,
			"evil.example/builder:latest",
		)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Name != helmchart.EpinioStageScripts {
			t.Fatalf("expected named fallback %q, got %q",
				helmchart.EpinioStageScripts, cfg.Name)
		}
	})

	t.Run("skips empty builder matcher", func(t *testing.T) {
		cluster := &kubernetes.Cluster{
			Kubectl: k8sfake.NewSimpleClientset(
				stagingScriptsConfigMap("empty-matcher", ns, ""),
				stagingScriptsConfigMap(helmchart.EpinioStageScripts, ns, "paketo*"),
			),
		}

		cfg, err := DetermineStagingScripts(ctx, cluster, ns, "other:1")
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Name != helmchart.EpinioStageScripts {
			t.Fatalf("expected fallback, got %q", cfg.Name)
		}
	})

	t.Run("errors when only a non-base wildcard exists", func(t *testing.T) {
		cluster := &kubernetes.Cluster{
			Kubectl: k8sfake.NewSimpleClientset(
				stagingScriptsConfigMap("legacy-wildcard", ns, "*"),
			),
		}

		_, err := DetermineStagingScripts(ctx, cluster, ns, "anything:1")
		if err == nil || !strings.Contains(err.Error(), "no matches, no fallback") {
			t.Fatalf("expected no-fallback error, got %v", err)
		}
	})

	t.Run("base pattern wins over jammy overlay for the default builder", func(t *testing.T) {
		cluster := &kubernetes.Cluster{
			Kubectl: k8sfake.NewSimpleClientset(
				stagingScriptsConfigMap(
					helmchart.EpinioStageScripts,
					ns,
					"paketobuildpacks/builder-jammy-full:*",
				),
				stagingScriptsConfigMap(
					"epinio-stage-scripts-jammy",
					ns,
					"paketobuildpacks/builder-jammy-*:*",
				),
			),
		}

		cfg, err := DetermineStagingScripts(
			ctx,
			cluster,
			ns,
			"paketobuildpacks/builder-jammy-full:0.3.495",
		)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Name != helmchart.EpinioStageScripts {
			t.Fatalf("expected base scripts %q, got %q",
				helmchart.EpinioStageScripts, cfg.Name)
		}
	})
}

func appWithBuilder(image, buildMode string) *unstructured.Unstructured {
	spec := map[string]interface{}{}
	if image != "" {
		spec["builderimage"] = image
	}
	if buildMode != "" {
		spec["buildmode"] = buildMode
	}
	return &unstructured.Unstructured{
		Object: map[string]interface{}{
			"spec": spec,
		},
	}
}

func builderImageAPICluster(
	t *testing.T,
	namespace string,
	items []unstructured.Unstructured,
	kubectl *k8sfake.Clientset,
) *kubernetes.Cluster {
	t.Helper()

	prevNS := viper.GetString("namespace")
	t.Cleanup(func() { viper.Set("namespace", prevNS) })
	viper.Set("namespace", namespace)

	listPath := "/apis/application.epinio.io/v1/namespaces/" + namespace + "/builderimages"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != listPath {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		payload := map[string]interface{}{
			"apiVersion": "application.epinio.io/v1",
			"kind":       "BuilderImageList",
			"items":      items,
		}
		if err := json.NewEncoder(w).Encode(payload); err != nil {
			t.Errorf("encode builder image list: %v", err)
		}
	}))
	t.Cleanup(srv.Close)

	return &kubernetes.Cluster{
		Kubectl:    kubectl,
		RestConfig: &restclient.Config{Host: srv.URL},
	}
}

func TestResolveStagingImagesAndScriptsAllowlist(t *testing.T) {
	ctx := context.Background()
	ns := "epinio"
	prevDefault := viper.GetString("default-builder-image")
	t.Cleanup(func() { viper.Set("default-builder-image", prevDefault) })
	viper.Set("default-builder-image", "paketo:jammy")

	scripts := k8sfake.NewSimpleClientset(
		stagingScriptsConfigMap(helmchart.EpinioStageScripts, ns, "paketo*"),
	)

	t.Run("rejects unregistered request image", func(t *testing.T) {
		cluster := builderImageAPICluster(t, ns, []unstructured.Unstructured{
			builderImageCR("standard", "paketo:jammy"),
		}, scripts)

		_, _, _, _, err := resolveStagingImagesAndScripts(
			ctx,
			cluster,
			models.StageRequest{BuilderImage: "evil.example/builder:latest"},
			appWithBuilder("", ""),
		)
		if err == nil || err.FirstStatus() != http.StatusBadRequest {
			t.Fatalf("expected 400 from the stage allowlist, got %v", err)
		}
		if !strings.Contains(err.Errors()[0].Title, "not registered") {
			t.Fatalf("expected not-registered message, got %q", err.Errors()[0].Title)
		}
		if strings.Contains(err.Errors()[0].Title, "stored builder image") {
			t.Fatalf("request image must not use the stored-image message, got %q", err.Errors()[0].Title)
		}
	})

	t.Run("rejects restage of unregistered stored image", func(t *testing.T) {
		cluster := builderImageAPICluster(t, ns, []unstructured.Unstructured{
			builderImageCR("standard", "paketo:jammy"),
		}, scripts)

		_, _, _, _, err := resolveStagingImagesAndScripts(
			ctx,
			cluster,
			models.StageRequest{},
			appWithBuilder("evil.example/old-freeform:1", ""),
		)
		if err == nil || err.FirstStatus() != http.StatusBadRequest {
			t.Fatalf("expected 400 for unregistered stored image, got %v", err)
		}
		title := err.Errors()[0].Title
		if !strings.Contains(title, "stored builder image") ||
			!strings.Contains(title, "not registered") {
			t.Fatalf("expected stored-image restage error, got %q", title)
		}
	})

	t.Run("allows registered stored image on restage", func(t *testing.T) {
		cluster := builderImageAPICluster(t, ns, []unstructured.Unstructured{
			builderImageCR("standard", "paketo:jammy"),
		}, scripts)

		_, _, builderImage, config, err := resolveStagingImagesAndScripts(
			ctx,
			cluster,
			models.StageRequest{},
			appWithBuilder("paketo:jammy", ""),
		)
		if err != nil {
			t.Fatalf("expected registered stored image to stage, got %v", err)
		}
		if builderImage != "paketo:jammy" {
			t.Fatalf("expected stored image, got %q", builderImage)
		}
		if config == nil || config.Name != helmchart.EpinioStageScripts {
			t.Fatalf("expected staging scripts, got %+v", config)
		}
	})
}

func TestResolveStagingImagesAndScriptsDockerfileSkipsAllowlist(t *testing.T) {
	ctx := context.Background()
	ns := "epinio"

	prevNS := viper.GetString("namespace")
	t.Cleanup(func() { viper.Set("namespace", prevNS) })
	viper.Set("namespace", ns)

	queried := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		queried = true
		http.Error(w, "builder image lookup is not used for dockerfile builds", http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)

	scripts := stagingScriptsConfigMap(helmchart.EpinioStageScripts, ns, "paketo*")
	scripts.Data["dockerfileBuildImage"] = "kaniko:1"

	cluster := &kubernetes.Cluster{
		Kubectl:    k8sfake.NewSimpleClientset(scripts),
		RestConfig: &restclient.Config{Host: srv.URL},
	}

	buildMode, _, builderImage, config, err := resolveStagingImagesAndScripts(
		ctx,
		cluster,
		models.StageRequest{BuildMode: models.BuildModeDockerfile},
		appWithBuilder("evil.example/old-freeform:1", models.BuildModeDockerfile),
	)
	if err != nil {
		t.Fatalf("dockerfile staging must skip the builder allowlist, got %v", err)
	}
	if queried {
		t.Fatal("dockerfile staging queried BuilderImages")
	}
	if buildMode != models.BuildModeDockerfile {
		t.Fatalf("expected dockerfile mode, got %q", buildMode)
	}
	if builderImage != "" {
		t.Fatalf("dockerfile staging must not resolve a builder image, got %q", builderImage)
	}
	if config == nil || config.DockerfileBuildImage != "kaniko:1" {
		t.Fatalf("expected dockerfile staging config, got %+v", config)
	}
}
