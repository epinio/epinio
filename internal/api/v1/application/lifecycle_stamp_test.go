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

package application

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/epinio/epinio/helpers/kubernetes"
	"github.com/epinio/epinio/internal/helmchart"
	"github.com/epinio/epinio/internal/metrics"
	"github.com/epinio/epinio/pkg/api/core/v1/models"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/spf13/viper"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	k8sfake "k8s.io/client-go/kubernetes/fake"
	restclient "k8s.io/client-go/rest"
)

func statusPatchCluster(t *testing.T, jobs ...*batchv1.Job) (*kubernetes.Cluster, *[][]byte) {
	t.Helper()
	prevMultiplier := viper.Get("timeout-multiplier")
	viper.Set("timeout-multiplier", 1)
	t.Cleanup(func() { viper.Set("timeout-multiplier", prevMultiplier) })

	var patches [][]byte
	jobByName := make(map[string]*batchv1.Job, len(jobs))
	objs := make([]runtime.Object, 0, len(jobs))
	for _, j := range jobs {
		jobByName[j.Name] = j
		objs = append(objs, j)
	}
	srv := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.Method == http.MethodPatch && strings.HasSuffix(r.URL.Path, "/status") {
				body, _ := io.ReadAll(r.Body)
				patches = append(patches, body)
				_, _ = w.Write([]byte(`{"apiVersion":"application.epinio.io/v1","kind":"App","metadata":{"name":"myapp","namespace":"workspace"}}`))
				return
			}
			if r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/jobs/") {
				parts := strings.Split(r.URL.Path, "/")
				if j, ok := jobByName[parts[len(parts)-1]]; ok {
					_ = json.NewEncoder(w).Encode(j)
					return
				}
			}
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"NotFound","code":404}`))
		},
	))
	t.Cleanup(srv.Close)

	return &kubernetes.Cluster{
		Kubectl:    k8sfake.NewSimpleClientset(objs...),
		RestConfig: &restclient.Config{Host: srv.URL},
	}, &patches
}

func TestBuildStampsLastBuildOnSuccess(t *testing.T) {
	start := metav1.NewTime(time.Date(2026, 11, 9, 10, 0, 0, 0, time.UTC))
	end := metav1.NewTime(start.Add(45 * time.Second))

	job := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "stage-ok",
			Namespace: helmchart.Namespace(),
		},
		Status: batchv1.JobStatus{
			StartTime:      &start,
			CompletionTime: &end,
			Succeeded:      1,
			Conditions: []batchv1.JobCondition{{
				Type:   batchv1.JobComplete,
				Status: corev1.ConditionTrue,
			}},
		},
	}

	cluster, patches := statusPatchCluster(t, job)
	app := models.NewAppRef("myapp", "workspace")
	succeeded := metrics.StagingCompletedTotal.WithLabelValues(
		metrics.StatusSuccess,
	)
	before := testutil.ToFloat64(succeeded)

	success, err := awaitBuild(
		context.Background(),
		cluster,
		app,
		"stage-1",
		[]batchv1.Job{*job},
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !success {
		t.Fatal("expected build to succeed")
	}

	if got := testutil.ToFloat64(succeeded); got != before+1 {
		t.Fatalf("expected 1 counted success, got %v", got-before)
	}
	if len(*patches) != 1 {
		t.Fatalf("expected 1 status patch, got %d", len(*patches))
	}

	var body struct {
		Status struct {
			LastBuild *models.LifecycleTiming `json:"lastbuild"`
		} `json:"status"`
	}
	if err := json.Unmarshal((*patches)[0], &body); err != nil {
		t.Fatalf("unmarshaling patch: %v", err)
	}
	if body.Status.LastBuild == nil {
		t.Fatalf("expected status.lastbuild in patch: %s", (*patches)[0])
	}
	if body.Status.LastBuild.DurationMs != 45000 {
		t.Fatalf("expected durationms 45000, got %d", body.Status.LastBuild.DurationMs)
	}
	if body.Status.LastBuild.Result != models.AppLifecycleSucceeded {
		t.Fatalf("expected result succeeded, got %q", body.Status.LastBuild.Result)
	}
	if body.Status.LastBuild.StageID != "stage-1" {
		t.Fatalf("expected stageid stage-1, got %q", body.Status.LastBuild.StageID)
	}
}

func TestBuildDoesNotStampOnFailure(t *testing.T) {
	job := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "stage-fail",
			Namespace: helmchart.Namespace(),
		},
		Status: batchv1.JobStatus{
			Failed: 1,
			Conditions: []batchv1.JobCondition{{
				Type:   batchv1.JobFailed,
				Status: corev1.ConditionTrue,
			}},
		},
	}

	cluster, patches := statusPatchCluster(t, job)
	app := models.NewAppRef("myapp", "workspace")
	failed := metrics.StagingCompletedTotal.WithLabelValues(
		metrics.StatusFailure,
	)
	before := testutil.ToFloat64(failed)

	success, err := awaitBuild(
		context.Background(),
		cluster,
		app,
		"stage-fail",
		[]batchv1.Job{*job},
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if success {
		t.Fatal("expected build to fail")
	}
	if len(*patches) != 0 {
		t.Fatalf("expected no status patch on failed build, got %d", len(*patches))
	}
	if got := testutil.ToFloat64(failed); got != before+1 {
		t.Fatalf("expected 1 counted failure, got %v", got-before)
	}
}

func TestDeployStampsLastDeployOnSuccess(t *testing.T) {
	cluster, patches := statusPatchCluster(t)
	app := models.NewAppRef("myapp", "workspace")
	started := time.Now().UTC().Add(-1500 * time.Millisecond)

	stampLastDeploy(context.Background(), cluster, app, "stage-2", started)

	if len(*patches) != 1 {
		t.Fatalf("expected 1 status patch, got %d", len(*patches))
	}

	var body struct {
		Status struct {
			LastDeploy *models.LifecycleTiming `json:"lastdeploy"`
		} `json:"status"`
	}
	if err := json.Unmarshal((*patches)[0], &body); err != nil {
		t.Fatalf("unmarshaling patch: %v", err)
	}
	if body.Status.LastDeploy == nil {
		t.Fatalf("expected status.lastdeploy in patch: %s", (*patches)[0])
	}
	if body.Status.LastDeploy.DurationMs < 1000 {
		t.Fatalf("expected durationms >= 1000, got %d", body.Status.LastDeploy.DurationMs)
	}
	if body.Status.LastDeploy.Result != models.AppLifecycleSucceeded {
		t.Fatalf("expected result succeeded, got %q", body.Status.LastDeploy.Result)
	}
	if body.Status.LastDeploy.StageID != "stage-2" {
		t.Fatalf("expected stageid stage-2, got %q", body.Status.LastDeploy.StageID)
	}
}

func TestRunDeployDoesNotStampOnFailure(t *testing.T) {
	cluster, patches := statusPatchCluster(t)
	app := models.NewAppRef("myapp", "workspace")
	req := models.DeployRequest{
		App:      app,
		Stage:    models.StageRef{ID: "stage-3"},
		ImageURL: "registry.local/apps/myapp:stage-3",
	}

	err := runDeploy(context.Background(), cluster, req, "admin", operationReporter{})
	if err == nil {
		t.Fatal("expected runDeploy to fail when App CR is missing")
	}
	if len(*patches) != 0 {
		t.Fatalf("expected no status patch on failed deploy, got %d", len(*patches))
	}
}
