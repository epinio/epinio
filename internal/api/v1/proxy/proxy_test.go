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

package proxy

import (
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"testing"
)

// The exec handler proxies a browser request for the Epinio wapi path to
// the kube pods/exec URL. kube must see its own path and query only.
func TestRewriteToSendsExactlyTheDestination(t *testing.T) {
	var got *http.Request
	kube := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			got = r
			w.WriteHeader(http.StatusOK)
		},
	))
	defer kube.Close()

	destination, err := url.Parse(
		kube.URL + "/api/v1/namespaces/workspace/pods/app-0/exec" +
			"?command=%2Fbin%2Fbash&container=app&tty=true",
	)
	if err != nil {
		t.Fatal(err)
	}

	proxy := &httputil.ReverseProxy{Rewrite: rewriteTo(destination)}
	req := httptest.NewRequest(
		http.MethodGet,
		"/wapi/v1/namespaces/workspace/applications/app/exec"+
			"?tty=true&instance=app-0&authtoken=secret",
		nil,
	)
	req.Header.Set("Authorization", "Bearer user-token")
	req.Header.Set("Cookie", "session=abc")
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "websocket")

	proxy.ServeHTTP(httptest.NewRecorder(), req)

	if got == nil {
		t.Fatal("the request never reached kube")
	}
	wantPath := "/api/v1/namespaces/workspace/pods/app-0/exec"
	if got.URL.Path != wantPath {
		t.Errorf("path = %q, want %q", got.URL.Path, wantPath)
	}
	if got.URL.RawQuery != destination.RawQuery {
		t.Errorf("query = %q, want %q", got.URL.RawQuery, destination.RawQuery)
	}
	if got.URL.Query().Has("authtoken") {
		t.Error("the caller's authtoken was forwarded to kube")
	}
	if got.Header.Get("Authorization") != "" {
		t.Error("the Authorization header was forwarded to kube")
	}
	if got.Header.Get("Cookie") != "" {
		t.Error("the Cookie header was forwarded to kube")
	}
	if got.Header.Get("Upgrade") != "websocket" {
		t.Errorf("Upgrade = %q, want websocket", got.Header.Get("Upgrade"))
	}
}

// The shared destination must not be changed by a proxied request.
func TestRewriteToLeavesTheDestinationAlone(t *testing.T) {
	destination, err := url.Parse("https://kube:6443/api/v1/x?y=1")
	if err != nil {
		t.Fatal(err)
	}
	before := destination.String()

	pr := &httputil.ProxyRequest{
		In:  httptest.NewRequest(http.MethodGet, "/wapi/v1/z?a=b", nil),
		Out: httptest.NewRequest(http.MethodGet, "/wapi/v1/z?a=b", nil),
	}
	rewriteTo(destination)(pr)
	pr.Out.URL.Path = "/changed"

	if destination.String() != before {
		t.Errorf("destination = %q, want %q", destination, before)
	}
}
