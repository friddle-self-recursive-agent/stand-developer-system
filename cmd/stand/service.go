package main

import (
	"context"
	"encoding/json"

	"github.com/friddle-self-recursive-agent/stand-developer-system/connectors/onedev"
)

const systemName = "stand-developer-system"
const defaultListen = "127.0.0.1:7811"

var ops = onedev.Ops()
var remoteOps = ops
var apiRoots = []string{"metrics", "version", "inner-devops", "snapshot", "workflows", "objects", "drafts", "events", "doc-history", "rev-content"}

func configure(c *config) error {
	c.invoke = func(ctx context.Context, op string, b json.RawMessage, remote bool) ([]byte, error) {
		var p onedev.Params
		if decode(b, &p) != nil || p.Validate(op) != nil || remote && (p.Offset < 0 || p.Count > 500) {
			return nil, errParams
		}
		return onedev.InvokeConfig(ctx, onedev.ChannelCLI, op, p)
	}
	return nil
}
