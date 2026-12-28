// Command trapcat-gui is a small desktop window for admins. It connects
// to a running trapcat agent and shows who was flagged or blocked.
package main

import (
	_ "embed"
	"flag"
	"fmt"
	"os"
	"runtime"

	tk "modernc.org/tk9.0"

	"github.com/trapcat-net/trapcat/internal/client"
	"github.com/trapcat-net/trapcat/internal/version"
)

//go:generate goversioninfo -64 -o resource_windows_amd64.syso versioninfo.json
//go:generate goversioninfo -64 -arm -o resource_windows_arm64.syso versioninfo.json

//go:embed logo.png
var logo []byte

func main() {
	config := flag.String("config", "", "trapcat config file to connect with")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: trapcat-gui [--config FILE]")
		flag.PrintDefaults()
	}
	flag.Parse()

	runtime.LockOSThread() // Tk must stay on one thread
	a := newApp()
	a.showStart()
	if *config != "" {
		a.openConfig(*config)
	}
	tk.App.Wait()
}

// app is the one window. It shows either the start screen or the lists.
// Its methods must run on the Tk thread.
type app struct {
	logo  *tk.Img
	icons icons
	page  *tk.TFrameWidget // current contents of the window
	view  *view            // nil on the start screen
	kept  widths           // of the columns
	path  string           // where they are kept
}

func newApp() *app {
	useNativeTheme()
	softSelection()
	a := &app{logo: tk.NewPhoto(tk.Data(logo)), icons: icons{}, path: widthsPath()}
	a.kept = loadWidths(a.path)
	tk.App.Configure(tk.Padx(0), tk.Pady(0))
	tk.App.IconPhoto(tk.DefaultIcon(), a.logo) // also for dialogs
	return a
}

// useNativeTheme makes the window look like classic programs on the system.
func useNativeTheme() {
	switch runtime.GOOS {
	case "windows":
		tk.StyleThemeUse("winnative")
	case "darwin":
		tk.StyleThemeUse("aqua")
	default:
		tk.StyleThemeUse("alt")
	}
}

// softSelection marks the selected row in light blue and leaves out the text
// color, so that red and purple rows keep theirs.
func softSelection() {
	tk.StyleMap("Treeview", tk.Background, "selected", "#c5dcf7", tk.Foreground, "disabled", "#808080")
}

// fontFamily is the font of normal text.
func fontFamily() string {
	if runtime.GOOS == "windows" {
		return "Segoe UI"
	}
	return "TkDefaultFont"
}

// newPage replaces the contents of the window.
func (a *app) newPage(title string) *tk.TFrameWidget {
	if a.view != nil {
		a.view.close()
		a.view = nil
	}
	if a.page != nil {
		tk.Destroy(a.page)
	}
	a.page = tk.TFrame()
	tk.Pack(a.page, tk.Fill("both"), tk.Expand(true))
	tk.App.WmTitle(title)
	return a.page
}

// connect opens the lists of the agent that c talks to. The path is its
// config file, or empty if it is on another computer.
func (a *app) connect(c *client.Client, path, use string) {
	if c.Exposed() && !ask("The connection to "+c.Host()+" is not encrypted.",
		"Others on the network could read the token. Use an SSH tunnel or https if you can.\n\nConnect anyway?") {
		return
	}
	a.showView(c, path, use)
}

func (a *app) about() {
	tk.MessageBox(tk.Title("About Trapcat"), tk.Msg("Trapcat"),
		tk.Detail("Build "+version.Build+" · "+version.Codename+"\n\nStops banned users from coming back.\ngithub.com/trapcat-net/trapcat"))
}

func showError(what string, err error) {
	tk.MessageBox(tk.Icon("error"), tk.Title("Trapcat"), tk.Msg(what), tk.Detail(err.Error()))
}

func ask(question, detail string) bool {
	return tk.MessageBox(tk.Icon("warning"), tk.Type("yesno"), tk.Title("Trapcat"), tk.Msg(question), tk.Detail(detail)) == "yes"
}
