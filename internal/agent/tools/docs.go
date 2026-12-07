package tools

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/mefoxdev/videruntime/internal/agent/knowledge"
	"github.com/mefoxdev/videruntime/internal/tdsl"
)

func (b *Box) docTools() []Tool {
	return []Tool{{
		Name: "vide_docs", Kind: Read,
		Description: `Knowledge about ViDE. topic "guide": how a project is made and how to work in it, the scene format and TrueDSL in short (read it first); "reference": every TrueDSL word, command, event, function and property with a one-line description.`,
		Schema:      schema([]string{"topic"}, [3]string{"topic", `{"type":"string","enum":["guide","reference"]}`, ""}),
		Run: func(_ context.Context, args json.RawMessage) Result {
			var a struct{ Topic string }
			if err := decode(args, &a); err != nil {
				return Fail("%v", err)
			}
			switch strings.ToLower(a.Topic) {
			case "guide":
				return Text("%s", knowledge.Guide)
			case "reference":
				return Text("%s", tdsl.Reference())
			}
			return Fail("topics: guide, reference")
		},
	}}
}
