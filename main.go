package main

import (
	_ "embed"
	"encoding/json"
	"os"

	"github.com/alecthomas/kong"
)

// releaseManifest is release-please's source of truth for the version, embedded
// so every build path reports the real release — no hardcoded constant to drift.
//
//go:embed .release-please-manifest.json
var releaseManifest []byte

// buildSuffix is appended to the version via -ldflags (the git shortrev in nix
// builds) to pin which commit a binary was built from. Empty for plain go build.
var buildSuffix string

// version is the released version from the manifest, plus the build suffix.
func version() string {
	var m map[string]string
	if json.Unmarshal(releaseManifest, &m) != nil || m["."] == "" {
		return "dev"
	}
	v := m["."]
	if buildSuffix != "" {
		v += "-" + buildSuffix
	}
	return v
}

var cli struct {
	Version kong.VersionFlag `short:"v" help:"Print the build version."`

	Open struct {
		Key           string `arg:"" optional:"" help:"Manifest key: <tmux server pid>-<pane> inside tmux, else a Claude Code session id."`
		Start         string `help:"Open at this image: an image key (as --print-position prints) or a 0-based index. Unknown or out of range falls back to the newest image." placeholder:"KEY|INDEX"`
		PrintPosition bool   `name:"print-position" help:"On exit, print the key of the image that was showing to stdout (nothing when the carousel is empty)."`
	} `cmd:"" default:"withargs" help:"Open the image carousel (default)."`

	Unseen struct {
		Key   string `arg:"" optional:"" help:"Manifest key, as for open."`
		Count bool   `default:"true" help:"Print the number of images in the manifest the carousel has not displayed yet (0 when there is no manifest)."`
	} `cmd:"" help:"Read the unseen-image count without starting the viewer; cheap enough to poll from a tmux format."`

	RenderDiagram struct {
		In  string `arg:"" help:"Input .d2 or .svg file."`
		Out string `arg:"" help:"Output .png file (a sibling .svg is written too)."`
	} `cmd:"" name:"render-diagram" help:"Compile a .d2 to PNG: d2 -> fix-fonts -> contrast -> resvg. A .svg is rasterized as-is."`

	PublishDiagram struct {
		File string `arg:"" help:"Diagram source (.d2, .svg or .png) under <state-dir>/images/diagrams/src/."`
		Pane string `help:"tmux pane (%id) whose carousel receives it. Default: $TMUX_PANE." placeholder:"%ID"`
		Open bool   `help:"Open the carousel beside the pane if no viewer is open, without moving focus."`
	} `cmd:"" name:"publish-diagram" help:"Render a diagram into a pane's carousel, replacing an earlier publish of the same name."`

	FlockFD struct {
		FD       int  `arg:"" name:"fd" help:"File descriptor inherited from the calling shell."`
		NonBlock bool `short:"n" help:"Exit 1 instead of waiting when the lock is held."`
	} `cmd:"" name:"flock-fd" help:"Exclusively lock an inherited fd; the lock outlives this process. Fallback for hooks where flock(1) is missing."`

	Render struct {
		From string `enum:"d2,mermaid" default:"d2" help:"Source language: d2 or mermaid (converted to D2 first)."`
		In   string `arg:"" help:"Input file, or - for stdin."`
		Out  string `arg:"" help:"Output file: .svg for SVG, anything else for PNG."`
	} `cmd:"" help:"Render one D2 or Mermaid diagram to SVG or PNG. Exits non-zero on a Mermaid chart type D2 can't express."`
}

func main() {
	ctx := kong.Parse(&cli,
		kong.Name("aeye"),
		kong.Description("Image carousel for coding agents, plus the diagram render pipeline."),
		kong.Vars{"version": version()},
		kong.UsageOnError(),
	)
	switch ctx.Command() {
	case "unseen", "unseen <key>":
		runUnseen(cli.Unseen.Key, os.Stdout)
	case "render-diagram <in> <out>":
		ctx.FatalIfErrorf(runRenderDiagram(cli.RenderDiagram.In, cli.RenderDiagram.Out))
	case "publish-diagram <file>":
		code, err := runPublishDiagram(cli.PublishDiagram.File, cli.PublishDiagram.Pane, cli.PublishDiagram.Open)
		ctx.FatalIfErrorf(err)
		os.Exit(code)
	case "flock-fd <fd>":
		os.Exit(runFlockFD(cli.FlockFD.FD, cli.FlockFD.NonBlock, os.Stderr))
	case "render <in> <out>":
		ctx.FatalIfErrorf(runRender(cli.Render.From, cli.Render.In, cli.Render.Out, os.Stdin))
	default: // "open" or "open <key>"
		ctx.FatalIfErrorf(runGallery(cli.Open.Key, cli.Open.Start, cli.Open.PrintPosition))
	}
}
