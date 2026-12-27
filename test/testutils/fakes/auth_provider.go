// Package fakes contains reusable fakes for external provider ports used by
// integration tests.
package fakes

import (
	"context"
	"sync"

	"github.com/hezbims/kiossku-golang-be/internal/platform/supabase"
)

// AuthProvider is a configurable fake for the Supabase Auth provider port.
type AuthProvider struct {
	mu         sync.Mutex
	calls      []supabase.SignUpInput
	signUpFunc func(context.Context, supabase.SignUpInput) (supabase.SignUpResult, error)
}

// SetSignUpFunc replaces the behavior used for subsequent SignUp calls.
func (p *AuthProvider) SetSignUpFunc(fn func(context.Context, supabase.SignUpInput) (supabase.SignUpResult, error)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.signUpFunc = fn
}

// SignUp records the call and delegates to the configured function.
func (p *AuthProvider) SignUp(ctx context.Context, input supabase.SignUpInput) (supabase.SignUpResult, error) {
	p.mu.Lock()
	p.calls = append(p.calls, input)
	fn := p.signUpFunc
	p.mu.Unlock()

	if fn == nil {
		return supabase.SignUpResult{}, nil
	}
	return fn(ctx, input)
}

// CallCount returns the number of recorded SignUp calls.
func (p *AuthProvider) CallCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.calls)
}

// Calls returns a copy of the recorded SignUp inputs.
func (p *AuthProvider) Calls() []supabase.SignUpInput {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]supabase.SignUpInput(nil), p.calls...)
}
