package supabase

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// ErrEmailAlreadyUsed is returned when Supabase obfuscates an existing
// confirmed email by returning a user with an empty identities list.
var ErrEmailAlreadyUsed = errors.New("email already used")

// SignUpInput contains the fields sent to Supabase Auth signup.
type SignUpInput struct {
	Email     string
	Password  string
	FullName  string
	PhoneE164 string
	AttemptID string
}

// SignUpResult is the normalized result of a successful Supabase signup.
type SignUpResult struct {
	UserID                    string
	EmailVerificationRequired bool
}

// APIError represents a non-success response from Supabase Auth.
type APIError struct {
	StatusCode int
	ErrorCode  string
	Message    string
	RawBody    string
}

func (e *APIError) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("supabase auth error (%d %s): %s", e.StatusCode, e.ErrorCode, e.Message)
	}
	return fmt.Sprintf("supabase auth error (%d %s)", e.StatusCode, e.ErrorCode)
}

// AuthClient talks to Supabase Auth over its REST API.
type AuthClient struct {
	baseURL    string
	apiKey     string
	httpClient *http.Client
}

// NewAuthClient creates a Supabase Auth REST client.
func NewAuthClient(baseURL, apiKey string, httpClient *http.Client) *AuthClient {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 10 * time.Second}
	}
	return &AuthClient{
		baseURL:    strings.TrimRight(baseURL, "/"),
		apiKey:     apiKey,
		httpClient: httpClient,
	}
}

type signUpRequest struct {
	Email    string         `json:"email"`
	Password string         `json:"password"`
	Data     map[string]any `json:"data"`
}

type signUpResponse struct {
	AccessToken string `json:"access_token"`
	User        *struct {
		ID               string            `json:"id"`
		Identities       []json.RawMessage `json:"identities"`
		EmailConfirmedAt *string           `json:"email_confirmed_at"`
	} `json:"user"`
}

// SignUp calls Supabase Auth POST /auth/v1/signup.
func (c *AuthClient) SignUp(ctx context.Context, input SignUpInput) (SignUpResult, error) {
	payload := signUpRequest{
		Email:    input.Email,
		Password: input.Password,
		Data: map[string]any{
			"full_name":               input.FullName,
			"phone_e164":              input.PhoneE164,
			"registration_attempt_id": input.AttemptID,
		},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return SignUpResult{}, fmt.Errorf("marshal signup request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/auth/v1/signup", bytes.NewReader(body))
	if err != nil {
		return SignUpResult{}, fmt.Errorf("create signup request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("apikey", c.apiKey)
	req.Header.Set("Authorization", "Bearer "+c.apiKey)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return SignUpResult{}, fmt.Errorf("supabase signup request: %w", err)
	}
	defer resp.Body.Close()

	rawBody, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return SignUpResult{}, fmt.Errorf("read supabase signup response: %w", err)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return SignUpResult{}, parseAPIError(resp.StatusCode, rawBody)
	}

	var parsed signUpResponse
	if err := json.Unmarshal(rawBody, &parsed); err != nil {
		return SignUpResult{}, fmt.Errorf("decode supabase signup response: %w", err)
	}
	if parsed.User == nil || parsed.User.ID == "" {
		return SignUpResult{}, &APIError{
			StatusCode: resp.StatusCode,
			ErrorCode:  "invalid_response",
			Message:    "signup response did not include a user",
			RawBody:    string(rawBody),
		}
	}
	if parsed.User.Identities != nil && len(parsed.User.Identities) == 0 {
		return SignUpResult{}, ErrEmailAlreadyUsed
	}

	confirmed := parsed.User.EmailConfirmedAt != nil && *parsed.User.EmailConfirmedAt != ""
	return SignUpResult{
		UserID:                    parsed.User.ID,
		EmailVerificationRequired: parsed.AccessToken == "" && !confirmed,
	}, nil
}

func parseAPIError(status int, rawBody []byte) *APIError {
	var parsed struct {
		ErrorCode        string `json:"error_code"`
		Code             any    `json:"code"`
		Msg              string `json:"msg"`
		Message          string `json:"message"`
		ErrorDescription string `json:"error_description"`
	}
	_ = json.Unmarshal(rawBody, &parsed)
	msg := parsed.Msg
	if msg == "" {
		msg = parsed.Message
	}
	if msg == "" {
		msg = parsed.ErrorDescription
	}
	return &APIError{
		StatusCode: status,
		ErrorCode:  parsed.ErrorCode,
		Message:    msg,
		RawBody:    string(rawBody),
	}
}
