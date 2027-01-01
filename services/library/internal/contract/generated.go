// Code generated from library.yaml (SHA256 7a74e358fb99fda6fd437fc60ab294905698fd2c336887c27b7f941fe7bea434); DO NOT EDIT.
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
	MaterialChangeDryRunRoute        = "/api/v1/console/material-change-requests/dry-run"
	MaterialChangeConfirmRoute       = "/api/v1/console/material-change-requests"
	MaterialChangeStatusRoute        = "/api/v1/console/material-change-requests/{request_id}"
	PublicMaterialCatalogRoute       = "/api/v1/public-materials"
	PublicMaterialTypeCountsRoute    = "/api/v1/public-materials/type-counts"
	DownloadStartRoute               = "/api/v1/public-materials/{material_id}/download-starts"
	GlobalDownloadAggregateRoute     = "/api/v1/public-materials/download-starts/aggregate"
	MaterialDownloadAggregateRoute   = "/api/v1/public-materials/{material_id}/download-starts/aggregate"
)
