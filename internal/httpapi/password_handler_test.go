package httpapi_test

import (
	"net/http"
	"strings"
	"testing"
)

func TestChangePasswordEndpointRequiresCSRFAndUpdatesCredentials(t *testing.T) {
	tc := setupTestContext(t)
	tc.createAdminSession(t)

	withoutCSRFRequest, err := http.NewRequest(http.MethodPut, "/api/v1/session/password", strings.NewReader(`{"currentPassword":"strongadminpassword123","newPassword":"new-password-456"}`))
	if err != nil {
		t.Fatal(err)
	}
	withoutCSRF := tc.doRequest(withoutCSRFRequest, true, false)
	if withoutCSRF.Code != http.StatusForbidden {
		t.Fatalf("missing CSRF status = %d, want 403", withoutCSRF.Code)
	}

	request, err := http.NewRequest(http.MethodPut, "/api/v1/session/password", strings.NewReader(`{"currentPassword":"strongadminpassword123","newPassword":"new-password-456"}`))
	if err != nil {
		t.Fatal(err)
	}
	response := tc.doRequest(request, true, true)
	if response.Code != http.StatusNoContent {
		t.Fatalf("change password status = %d: %s", response.Code, response.Body.String())
	}
	if _, err := tc.authService.Login(t.Context(), "admin", "new-password-456"); err != nil {
		t.Fatalf("new password did not work: %v", err)
	}
}
