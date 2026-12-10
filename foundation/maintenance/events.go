package maintenance

// Enabled is dispatched by the down command after the application enters
// maintenance mode, the source framework's MaintenanceModeEnabled event.
type Enabled struct{}

// Disabled is dispatched by the up command after the application leaves
// maintenance mode, the source framework's MaintenanceModeDisabled event.
type Disabled struct{}
