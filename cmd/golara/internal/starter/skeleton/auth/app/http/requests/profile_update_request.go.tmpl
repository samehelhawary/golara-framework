package requests

import (
	"fmt"

	"github.com/samehelhawary/golara-framework/auth"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/validation"
)

// ProfileUpdateRequest updates the signed-in user's profile.
type ProfileUpdateRequest struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

// Rules are the validation rules of the request: the address must be
// unique among the other users.
func (*ProfileUpdateRequest) Rules(c *http.Ctx) validation.Rules {
	return validation.Rules{
		"name":  "required|string|max:255",
		"email": fmt.Sprintf("required|string|lowercase|email|max:255|unique:users,email,%v", auth.ID(c)),
	}
}
