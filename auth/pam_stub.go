//go:build nopam

package auth

import "fmt"

// PAMAvailable reports whether this build links to PAM.
const PAMAvailable = false

type stubAuthenticator struct{}

func NewPAMAuthenticator(service string) Authenticator {
	return stubAuthenticator{}
}

type stubLoginSession struct{}

func (s *stubLoginSession) Username() string {
	return ""
}

func (s *stubLoginSession) SetEnv(key, value string) error {
	return nil
}

func (s *stubLoginSession) OpenSession() error {
	return nil
}

func (s *stubLoginSession) Env() ([]string, error) { return nil, fmt.Errorf("PAM is unavailable") }

func (s *stubLoginSession) DrainNotices() []Notice {
	return nil
}

func (s *stubLoginSession) CloseSession() error {
	return nil
}

func (stubAuthenticator) Authenticate(username, password string) (LoginSession, error) {
	return nil, fmt.Errorf("pam authentication is not available in this build (rebuild without -tags nopam)")
}

func NewPAMConversationAuthenticator(string) ConversationAuthenticator { return stubAuthenticator{} }
func (stubAuthenticator) AuthenticateConversation(Conversation, string) (LoginSession, error) {
	return nil, fmt.Errorf("pam authentication is not available in this build (rebuild without -tags nopam)")
}
