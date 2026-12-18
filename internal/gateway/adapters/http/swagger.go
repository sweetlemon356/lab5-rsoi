package httpadapter

import (
	_ "embed"
	"net/http"

	"github.com/sweetlemon356/lab5-rsoi/internal/platform/swagger"
)

//go:embed openapi.json
var openAPISpec []byte

func registerSwagger(mux *http.ServeMux) {
	swagger.Register(mux, "Hotels Booking System", openAPISpec)
}
