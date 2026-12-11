// A visual preview of the usage page, for comparing it against the reference
// screenshots. It runs only when VEYLO_PREVIEW names a directory, so the suite
// stays headless-only.

package view_test

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"veylo/assets"
	"veylo/internal/features/usage/view"
	"veylo/internal/ui/theme"
	"veylo/internal/ui/uitest"
)

func TestPreviewUsage(t *testing.T) {
	dir := os.Getenv("VEYLO_PREVIEW")
	if dir == "" {
		t.Skip("set VEYLO_PREVIEW=<dir>")
	}
	reg, err := theme.NewRegistry(assets.Themes())
	if err != nil {
		t.Fatal(err)
	}
	shown := theme.NewResolver(reg).Resolve(theme.Inputs{Mode: theme.ModeDark})
	theme.Enter(shown)
	defer theme.Exit()

	day := func(offset int) string { return time.Now().AddDate(0, 0, offset).Format("2006-01-02") }
	data := view.PageData{Ready: true}
	data.Daily = []view.Day{
		{Day: day(0), Input: 20_000, Output: 5_000, Calls: 2},
		{Day: day(-1), Input: 30_000, Output: 5_000, Calls: 2},
		{Day: day(-3), Input: 28_000, Output: 4_800, Calls: 1},
	}
	data.ModelDays = []view.ModelDay{
		{Day: day(0), Model: "deepseek-v4.1-flash", Input: 20_000, Output: 5_000},
		{Day: day(-1), Model: "deepseek-v4.1-flash", Input: 30_000, Output: 5_000},
		{Day: day(-3), Model: "deepseek-v4.1-flash", Input: 28_000, Output: 4_800},
	}
	data.ThreadDays = []view.ThreadDay{
		{Thread: "t1", Day: day(0)}, {Thread: "t2", Day: day(0)},
		{Thread: "t2", Day: day(-1)}, {Thread: "t3", Day: day(-1)},
		{Thread: "t4", Day: day(-3)},
	}
	p := view.NewPage(data)
	tt := uitest.New(t, func() {
		ui.Box().Style(
			style.Width(style.Percent(100)), style.Height(style.Fill),
			style.Background(theme.T().Color.Bg.Canvas),
		).Children(func() { p.View() })
	}, 1000, 900)
	tt.SetLocale("zh-Hans")
	tt.Frame()
	img := tt.Image()
	out := filepath.Join(dir, "usage-page.png")
	file, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := png.Encode(file, img); err != nil {
		t.Fatal(err)
	}
	tt.MoveTo(ui.Point{X: 700, Y: 700})
	tt.Frame()
	hover := filepath.Join(dir, "usage-page-hover.png")
	hfile, err := os.Create(hover)
	if err != nil {
		t.Fatal(err)
	}
	defer hfile.Close()
	if err := png.Encode(hfile, tt.Image()); err != nil {
		t.Fatal(err)
	}
	t.Logf("wrote %s and %s", out, hover)
}
