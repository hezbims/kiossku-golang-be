package register

// RegisterRequest is the JSON body of POST /api/auth/register.
type RegisterRequest struct {
	Email            string `json:"email"`
	FullName         string `json:"full_name"`
	Password         string `json:"password"`
	PhoneCountryCode string `json:"phone_country_code"`
	PhoneNumber      string `json:"phone_number"`
}

// RegisterResult is returned on a successful registration.
type RegisterResult struct {
	UserID                    string `json:"user_id"`
	EmailVerificationRequired bool   `json:"email_verification_required"`
}

// RegisterInput is a validated and normalized registration payload.
type RegisterInput struct {
	Email     string
	FullName  string
	Password  string
	PhoneE164 string
}
