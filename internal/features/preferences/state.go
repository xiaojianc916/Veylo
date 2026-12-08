package preferences

// State is the appearance values the shell needs every frame. They are cached
// here because resolving the theme must not read the database in a render; the
// settings listener updates them on the UI thread.
type State struct {
	Mode     string
	Contrast string
	Follow   bool
	Loaded   bool
}
