//go:build ngchat_demo

package emote

import _ "embed"

// This original face belongs to the loopback demo room.
//
//go:embed art/demo.png
var demoFace []byte

func init() { demoPNG = demoFace }
