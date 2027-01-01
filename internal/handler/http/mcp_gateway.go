package http

import (
	"github.com/gin-gonic/gin"

	"go.orx.me/apps/butter/internal/mcpgateway"
)

// mcpGatewayPath is where MCP clients reach a server of a workspace with a gateway
// key. AuthMiddleware leaves this route alone: no other credential works here, and
// a gateway key works nowhere else.
const mcpGatewayPath = "/api/workspaces/:workspace_id/mcp-gateway/:server_id"

// RegisterMCPGateway mounts the gateway.
func RegisterMCPGateway(r *gin.Engine, gateway *mcpgateway.Gateway) {
	r.Any(mcpGatewayPath, func(c *gin.Context) {
		gateway.Serve(c.Writer, c.Request, c.Param("workspace_id"), c.Param("server_id"))
	})
}
