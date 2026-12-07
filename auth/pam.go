//go:build !nopam

package auth

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/msteinert/pam/v2"
)

// PAMAvailable reports whether this build links to PAM.
const PAMAvailable = true

type pamAuthenticator struct {
	Service string
}

func NewPAMAuthenticator(service string) Authenticator {
	if service == "" {
		service = "login"
	}
	return &pamAuthenticator{Service: service}
}

func getTTY() string {
	for _, fd := range []uintptr{os.Stdin.Fd(), os.Stdout.Fd()} {
		if tty, err := os.Readlink(fmt.Sprintf("/proc/self/fd/%d", fd)); err == nil && strings.HasPrefix(tty, "/dev/") {
			return strings.TrimPrefix(tty, "/dev/")
		}
	}
	return ""
}

type pamTxAdapter struct {
	tx *pam.Transaction
}

func (a *pamTxAdapter) SetItemTTY(tty string) error {
	return a.tx.SetItem(pam.Tty, tty)
}

func (a *pamTxAdapter) GetItemUser() (string, error) {
	return a.tx.GetItem(pam.User)
}

func (a *pamTxAdapter) Authenticate() error {
	err := a.tx.Authenticate(0)
	if errors.Is(err, pam.ErrAuth) || errors.Is(err, pam.ErrUserUnknown) {
		return errors.Join(ErrAuthenticationRejected, err)
	}
	return err
}

func (a *pamTxAdapter) AcctMgmt() error {
	err := a.tx.AcctMgmt(0)
	if errors.Is(err, pam.ErrNewAuthtokReqd) {
		return errors.Join(ErrNewAuthTokenRequired, err)
	}
	return err
}
func (a *pamTxAdapter) ChangeAuthToken() error { return a.tx.ChangeAuthTok(pam.ChangeExpiredAuthtok) }

func (a *pamTxAdapter) PutEnv(nameval string) error {
	return a.tx.PutEnv(nameval)
}

func (a *pamTxAdapter) SetCred(flag pamCredFlag) error {
	switch flag {
	case credEstablish:
		return a.tx.SetCred(pam.EstablishCred)
	case credDelete:
		return a.tx.SetCred(pam.DeleteCred)
	default:
		return fmt.Errorf("unsupported PAM credential flag: %v", flag)
	}
}

func (a *pamTxAdapter) OpenSession() error {
	return a.tx.OpenSession(0)
}

func (a *pamTxAdapter) GetEnvList() (map[string]string, error) {
	return a.tx.GetEnvList()
}

func (a *pamTxAdapter) CloseSession() error {
	return a.tx.CloseSession(0)
}

func (a *pamTxAdapter) End() error {
	return a.tx.End()
}

func mapPamStyle(style pam.Style) (pamConvStyle, bool) {
	switch style {
	case pam.PromptEchoOff:
		return convPromptEchoOff, true
	case pam.PromptEchoOn:
		return convPromptEchoOn, true
	case pam.ErrorMsg:
		return convErrorMsg, true
	case pam.TextInfo:
		return convTextInfo, true
	default:
		return 0, false
	}
}

func NewPAMConversationAuthenticator(service string) ConversationAuthenticator {
	if service == "" {
		service = "login"
	}
	return &pamAuthenticator{Service: service}
}

func (a *pamAuthenticator) start(username string) func(func(pamConvStyle, string) (string, error)) (pamHandle, error) {
	return func(converse func(pamConvStyle, string) (string, error)) (pamHandle, error) {
		transaction, err := pam.StartFunc(a.Service, username, func(style pam.Style, message string) (string, error) {
			mapped, ok := mapPamStyle(style)
			if !ok {
				return converse(pamConvStyle(-1), message)
			}
			return converse(mapped, message)
		})
		if err != nil {
			return nil, err
		}
		return &pamTxAdapter{tx: transaction}, nil
	}
}

func (a *pamAuthenticator) Authenticate(username, password string) (LoginSession, error) {
	return runPAMAuthenticate(username, password, getTTY(), a.start(username))
}
func (a *pamAuthenticator) AuthenticateConversation(conversation Conversation, tty string) (LoginSession, error) {
	return runPAMConversation(conversation, tty, a.start(""))
}
