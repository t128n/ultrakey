// Package assets embeds Ultrakey's tray and application icons.
package assets

import _ "embed"

var (
	//go:embed icon.png
	IconPNG []byte
	//go:embed icon_template.png
	IconTemplatePNG []byte
	//go:embed icon.ico
	IconICO []byte
	//go:embed icon_256.png
	Icon256PNG []byte
)
