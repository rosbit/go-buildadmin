package health

import (
	"github.com/rosbit/x-fiber"

	"go-buildadmin/internal/response"
)

// Handler 健康检查（探活，不参与业务语义）。
func Handler(c *xf.Context) error {
	return response.Success(c, map[string]string{"status": "ok"})
}
