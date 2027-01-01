// Code generated from library.yaml (SHA256 c61184898e24bfce88dc63bc43f285ebc4bfc46c0f4a55f45f3db6331c2fe18a); DO NOT EDIT.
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
	ConsoleAuditRoute                = "/api/v1/console/audit"
	PublicMaterialCatalogRoute       = "/api/v1/public-materials"
	PublicMaterialTypeCountsRoute    = "/api/v1/public-materials/type-counts"
	DownloadStartRoute               = "/api/v1/public-materials/{material_id}/download-starts"
	GlobalDownloadAggregateRoute     = "/api/v1/public-materials/download-starts/aggregate"
	MaterialDownloadAggregateRoute   = "/api/v1/public-materials/{material_id}/download-starts/aggregate"
)
