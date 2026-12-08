---
title: Validate a login deployment
weight: 90
---
# Validate a login deployment

For an installed-release check, use a spare VT and test account. Keep the
working desktop and an administrator recovery terminal available. Record the
installed GoCDM version, distribution, PAM service and getty VT.

1. Run `gocdm doctor` from the current desktop and `gocdm doctor --mode=login` for
   the intended getty configuration. Save text or JSON if a finding needs review.
2. On the spare VT, check the centered prompt, focused field, password masking
   and warning acknowledgement. Press **F2** and return while entering a response.
3. Sign in successfully, then try one incorrect password and retry with the
   correct password. Confirm PAM notices and MOTD remain readable.
4. Select a console shell. Check the account, working directory, `$HOME`,
   `$SHELL`, and expected login startup files.
5. Select an installed X11 session. On logind systems, check
   `loginctl session-status` for the actual owner, seat, type and VT. Confirm
   the existing desktop remains accessible and the X11 session can log out.
6. Test an installed Wayland session if a second compositor is supported on
   the machine. Check the same session metadata and runtime directory, then
   log out.
7. Log in again after logout. If a session fails during the test, check for a
   visible error and a usable recovery VT. Collect the originating getty journal
   and the Xorg log from that attempt if applicable.
8. Restore any spare-VT service override created for the test. Verify the original
   login remains available.

For the existing dry-run X11 VT probe, read and manually run
[`scripts/manual/locktty_xtty_keep_test.sh`](https://github.com/arran4/gocdm/blob/master/scripts/manual/locktty_xtty_keep_test.sh).
It is a diagnostic probe, not proof of successful login or authorization to modify a service.

Run the isolated console echo and restoration probe with
`scripts/manual/pam-console-pty.sh`. For native PAM test fixtures, run
`go test -race -tags pam_integration ./auth` on Linux with PAM development headers.
These exercises use temporary services or pseudoterminals. They leave host PAM and
getty settings alone.

Record actual system, init/PAM stack, binary commit, outcomes and sanitized logs in
the relevant GitHub PR or issue. The installed-system checks cover hardware,
local PAM policy and desktop combinations that automated tests cannot verify.
