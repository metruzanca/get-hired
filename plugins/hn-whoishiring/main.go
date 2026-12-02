package main

import (
	goplugin "github.com/hashicorp/go-plugin"
	"github.com/metruzanca/get-hired/pluginapi"
)

func main() {
	goplugin.Serve(&goplugin.ServeConfig{
		HandshakeConfig: pluginapi.Handshake,
		Plugins:         pluginapi.PluginSet(&HackerNews{}),
		GRPCServer:      goplugin.DefaultGRPCServer,
	})
}
