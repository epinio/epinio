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

package configurationbinding

import (
	"slices"

	"github.com/epinio/epinio/helpers/kubernetes"
	apiapp "github.com/epinio/epinio/internal/api/v1/application"
	"github.com/epinio/epinio/internal/api/v1/response"
	"github.com/epinio/epinio/internal/configurations"
	apierror "github.com/epinio/epinio/pkg/api/core/v1/errors"
	"github.com/epinio/epinio/pkg/api/core/v1/models"
	"github.com/gin-gonic/gin"
)

// Delete handles the API endpoint /namespaces/:namespace/applications/:app/configurationbindings/:configuration
// It removes the binding between the specified configuration and application
func Delete(c *gin.Context) apierror.APIErrors {
	ctx := c.Request.Context()
	namespace := c.Param("namespace")
	appName := c.Param("app")
	configurationName := c.Param("configuration")

	cluster, err := kubernetes.GetCluster(ctx)
	if err != nil {
		return apierror.InternalError(err)
	}

	config, err := configurations.Lookup(ctx, cluster, namespace, configurationName)
	if err != nil && err.Error() == "configuration not found" {
		return apierror.ConfigurationIsNotKnown(configurationName)
	}
	if err != nil {
		return apierror.InternalError(err)
	}

	if config.Origin != "" {
		// [BELONG] keep in sync with same marker in the client
		return apierror.NewBadRequestErrorf("Configuration '%s' belongs to service '%s', use service requests",
			config.Name,
			config.Origin)
	}

	app, apiErr := DeleteBinding(
		ctx,
		cluster,
		namespace,
		appName,
		[]string{configurationName},
	)
	if apiErr != nil {
		return apiErr
	}

	// The app is as it was before the unbind. Unbinding a configuration
	// it never had changes nothing, so it must not redeploy.
	if !slices.Contains(
		app.Configuration.Configurations,
		configurationName,
	) {
		response.OK(c)
		return nil
	}

	apiapp.RespondRedeploys(c, apiapp.RedeployIfRunning(
		ctx,
		cluster,
		[]models.App{*app},
		false,
	))
	return nil
}
