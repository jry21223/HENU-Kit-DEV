// Code generated from library.yaml (SHA256 f01e1b463baeb4d99e45992b4b1a2c9e5a12e42246939d154ac1032cb339b7ed); DO NOT EDIT.
package contract

const (
	HealthRoute                      = "/healthz"
	SummaryRoute                     = "/api/v1/console-summary"
	ReadinessRoute                   = "/api/v1/console-readiness"
	WorkspaceRoute                   = "/api/v1/workspace"
	CommandRoute                     = "/api/v1/commands"
	OperationRoute                   = "/api/v1/operations/{operation}"
	ConsoleMaterialsRoute            = "/api/v1/console/materials"
	ConsoleMaterialAccessStatusRoute = "/api/v1/console/materials/{material_id}/access-status"
	PublicMaterialCatalogRoute       = "/api/v1/public-materials"
	PublicMaterialTypeCountsRoute    = "/api/v1/public-materials/type-counts"
	DownloadStartRoute               = "/api/v1/public-materials/{material_id}/download-starts"
	GlobalDownloadAggregateRoute     = "/api/v1/public-materials/download-starts/aggregate"
	MaterialDownloadAggregateRoute   = "/api/v1/public-materials/{material_id}/download-starts/aggregate"
)
