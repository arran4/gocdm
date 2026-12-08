package auth

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
)

type pamConvStyle int

const (
	convPromptEchoOff pamConvStyle = iota
	convPromptEchoOn
	convErrorMsg
	convTextInfo
)

type pamCredFlag int

const (
	credEstablish pamCredFlag = iota
	credDelete
)

type pamHandle interface {
	SetItemTTY(tty string) error
	GetItemUser() (string, error)
	Authenticate() error
	AcctMgmt() error
	PutEnv(nameval string) error
	SetCred(flag pamCredFlag) error
	OpenSession() error
	GetEnvList() (map[string]string, error)
	CloseSession() error
	End() error
}

type noticeBuffer struct {
	mu      sync.Mutex
	notices []Notice
}

func (b *noticeBuffer) Add(style NoticeStyle, msg string) {
	if strings.TrimSpace(msg) == "" {
		return
	}
	b.mu.Lock()
	b.notices = append(b.notices, Notice{Style: style, Text: msg})
	b.mu.Unlock()
}

func (b *noticeBuffer) Drain() []Notice {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.notices) == 0 {
		return nil
	}
	out := make([]Notice, len(b.notices))
	copy(out, b.notices)
	b.notices = nil
	return out
}

func (b *noticeBuffer) FormatForError() string {
	drained := b.Drain()
	if len(drained) == 0 {
		return ""
	}
	parts := make([]string, 0, len(drained))
	for _, n := range drained {
		if trimmed := strings.TrimSpace(n.Text); trimmed != "" {
			parts = append(parts, trimmed)
		}
	}
	return strings.Join(parts, "; ")
}

type managedLoginSession struct {
	mu                   sync.Mutex
	handle               pamHandle
	conversation         *conversationState
	username             string
	notices              *noticeBuffer
	credentialsAttempted bool
	sessionAttempted     bool
	closed               bool
}

func (s *managedLoginSession) Username() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.username
}

// SetTTY binds the session phase to the validated terminal. It must run
// before credentials and session establishment.
func (s *managedLoginSession) SetTTY(tty string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.credentialsAttempted {
		return fmt.Errorf("cannot set PAM terminal after session establishment begins")
	}
	if tty == "" || strings.ContainsRune(tty, '\x00') {
		return fmt.Errorf("invalid PAM terminal")
	}
	return s.handle.SetItemTTY(tty)
}

func (s *managedLoginSession) SetEnv(key, value string) error {
	if key == "" || strings.ContainsAny(key, "=\x00") {
		return fmt.Errorf("invalid PAM environment key %q", key)
	}
	if strings.ContainsRune(value, '\x00') {
		return fmt.Errorf("invalid PAM environment value for %q", key)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return fmt.Errorf("cannot set PAM environment on closed session")
	}
	if s.sessionAttempted {
		return fmt.Errorf("cannot set PAM environment %q after session is opened", key)
	}
	return s.handle.PutEnv(key + "=" + value)
}

func (s *managedLoginSession) OpenSession() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return fmt.Errorf("cannot open closed PAM session")
	}
	if s.sessionAttempted {
		return fmt.Errorf("PAM session is already open")
	}
	s.credentialsAttempted = true
	credentialErr := s.handle.SetCred(credEstablish)
	if err := s.conversation.finishStage("PAM establish credentials", credentialErr); err != nil {
		notices := s.legacyErrorNotices()
		return formatStageError("PAM establish credentials failed", err, notices, s.closeLocked())
	}
	s.sessionAttempted = true
	openErr := s.handle.OpenSession()
	if err := s.conversation.finishStage("PAM open session", openErr); err != nil {
		notices := s.legacyErrorNotices()
		return formatStageError("PAM open session failed", err, notices, s.closeLocked())
	}
	return nil
}

func (s *managedLoginSession) Env() ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.handle == nil {
		return nil, fmt.Errorf("cannot retrieve environment from closed PAM transaction")
	}
	envMap, err := s.handle.GetEnvList()
	if err != nil {
		return nil, fmt.Errorf("PAM environment retrieval: %w", err)
	}
	keys := make([]string, 0, len(envMap))
	for k := range envMap {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	env := make([]string, 0, len(keys))
	for _, k := range keys {
		env = append(env, k+"="+envMap[k])
	}
	return env, nil
}

func (s *managedLoginSession) DrainNotices() []Notice {
	if s.notices == nil {
		return nil
	}
	return s.notices.Drain()
}

func (s *managedLoginSession) CloseSession() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closeLocked()
}

func (s *managedLoginSession) closeLocked() error {
	if s.closed || s.handle == nil {
		return nil
	}
	s.closed = true
	var failures []error
	if s.sessionAttempted {
		s.sessionAttempted = false
		if err := s.conversation.finishStage("PAM close session", s.handle.CloseSession()); err != nil {
			failures = append(failures, err)
		}
	}
	if s.credentialsAttempted {
		s.credentialsAttempted = false
		if err := s.conversation.finishStage("PAM delete credentials", s.handle.SetCred(credDelete)); err != nil {
			failures = append(failures, err)
		}
	}
	if err := s.conversation.finishStage("PAM end", s.handle.End()); err != nil {
		failures = append(failures, err)
	}
	return errors.Join(failures...)
}

func formatStageError(prefix string, stageErr error, noticeText string, cleanupErr error) error {
	err := stageErr
	var stage *StageError
	if !errors.As(stageErr, &stage) {
		err = fmt.Errorf("%s: %w", prefix, stageErr)
	}
	if cleanupErr != nil {
		err = errors.Join(err, &CleanupError{Err: cleanupErr})
	}
	if noticeText != "" {
		err = fmt.Errorf("%w: %s", err, noticeText)
	}
	return err
}

func (s *managedLoginSession) legacyErrorNotices() string {
	if s.notices == nil {
		return ""
	}
	return s.notices.FormatForError()
}

func runPAMAuthenticate(username, password, tty string, start func(func(pamConvStyle, string) (string, error)) (pamHandle, error)) (LoginSession, error) {
	fixed := &fixedConversation{username: username, password: password, notices: &noticeBuffer{}}
	// Clearing fields releases retained references; Go strings are not securely erasable.
	defer func() { fixed.username = ""; fixed.password = "" }()
	session, err := runPAMConversation(fixed, tty, start)
	if err != nil {
		if text := fixed.notices.FormatForError(); text != "" {
			return nil, fmt.Errorf("%w: %s", err, text)
		}
	}
	return session, err
}
