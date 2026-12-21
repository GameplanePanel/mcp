package panel

import (
	"errors"
	"net/http"
	"testing"

	"github.com/GameplanePanel/gameplane/mcp-server/internal/reader"
)

// ModuleSource is read by listing, so a missing one must still look like the
// API's own 404.
func TestGetCRDMissingModuleSourceIsNotFound(t *testing.T) {
	c, _ := newTestClient(t, map[string]handlerFunc{
		"/modules/sources": reply(`{"items":[{"metadata":{"name":"official"}}]}`),
	})
	obj, err := c.GetCRD(reader.WithTarget(t.Context(), reader.Target{Cluster: "prod"}), "ModuleSource", "", "community")
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != http.StatusNotFound {
		t.Fatalf("GetCRD = %v, %v; want a 404 APIError", obj, err)
	}
	if want := `not found: ModuleSource "community" not found`; apiErr.Error() != want {
		t.Errorf("error = %q, want %q", apiErr.Error(), want)
	}
}
