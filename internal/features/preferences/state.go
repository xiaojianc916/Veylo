package preferences

// State is the appearance values the shell needs every frame. They are cached
// here because resolving the theme must not read the database in a render; the
// settings listener updates them on the UI thread.
type State struct {
	Mode     string
	Contrast string
	Follow   bool
	Loaded   bool
	// LightTheme and DarkTheme are the selected theme IDs; the resolver reads
	// them every frame.
	LightTheme string
	DarkTheme  string
	// Workspace is the default workspace the shell reads every frame.
	Workspace string
}
