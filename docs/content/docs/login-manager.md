---
title: Test as a getty login manager
weight: 30
---
# Test as a getty login manager

This is an opt-in administrator workflow for a **disposable test system**. The
development branch requires real-system validation before a production deployment.
Keep your existing tty1 login and
another administrator session working throughout the test.

Use a PAM-enabled binary. Confirm that your distribution provides the chosen PAM service and that its policy supplies the intended account checks, session,
logind/elogind and credentials. GoCDM defaults to service `login`; use `-pam-service`
to select an administrator-provided alternative. Do not copy a permissive policy
or remove an existing authentication requirement to make a test pass.

The login UI follows the configured PAM service's prompts, including separate
verification challenges. Hidden responses are masked in the TUI. Use
`-tui-login=false` for a line-oriented prompt with hidden terminal echo. Escape
cancels either adapter. In the line-oriented prompt, Ctrl-C and Ctrl-D also cancel.
When PAM requires a password change, the configured password stack provides the
prompts and applies its policy. Use the distribution's supported recovery path
if the stack cannot complete the change.

Press **F2** at a PAM prompt or in the authenticated session menu to open the
health report. Press **Enter**, **Esc** or **F2** to return. The current response
and focus are preserved. Startup warnings may ask for one acknowledgement
before the first prompt. Session-specific findings can appear after authentication
when the account and terminal can be checked. PAM notices and MOTD are displayed
separately. In line-oriented mode, advisory findings are printed without an
interactive acknowledgement.

Install the binary with ordinary mode 0755. Start direct login from your getty
service with its expected root credentials. Configuration and theme files read
before login must live in a root-controlled directory and be regular root-owned
files without symlink components or group/other write permissions.

## Desktop data paths on systemd

For a direct graphical login on Linux, GoCDM uses the authenticated user's
existing systemd manager data search paths, when available, before starting the
desktop. The manager's `XDG_DATA_DIRS` order is retained, followed by any
distinct absolute paths supplied by PAM. This lets distribution environment
generators contribute desktop entries and icons without GoCDM having to know
which packages provide them. Only this variable is used; identity and other
session variables remain under the existing PAM and session policy. The
optional read-only lookup uses the distribution's `busctl` tool. If the
manager or tool is unavailable, or its paths are invalid, the environment is
left unchanged.

An already running or lingering user manager can have an older override from
a previous session. GoCDM does not reset or mutate that manager. To diagnose
missing application icons, compare `printenv XDG_DATA_DIRS` with
`systemctl --user show-environment | grep '^XDG_DATA_DIRS='` in the affected
user session. Correct a confirmed stale override once with
`systemctl --user unset-environment XDG_DATA_DIRS` as that user. Existing
desktop processes retain their environment, so test a new graphical login.
Do not use this as a recurring login step.

## Use a spare systemd VT

Choose an unused VT, such as tty2. Save any existing local override first. From the
recovery session, run `sudo systemctl edit getty@tty2.service` and enter:

```ini
[Service]
ExecStart=
ExecStart=-/usr/local/bin/gocdm -mode=login
StandardInput=tty
StandardOutput=tty
StandardError=tty
TTYPath=/dev/%I
TTYReset=yes
TTYVHangup=yes
TTYVTDisallocate=yes
```

Then reload and restart **only that spare service**:

```sh
sudo systemctl daemon-reload
sudo systemctl restart getty@tty2.service
```

Switch to tty2 and authenticate with a test account. First choose a console shell,
then test the relevant [desktop path](../desktops/). Confirm identity, home, working
directory, PAM notices and logout. Repeat login and verify no stale session remains.
See [manual validation](../validation/) for the checks and evidence to record.

`-mode=login`/`-login` requires root and a real interactive terminal for actual launch.
It refuses an existing graphical or SSH context. Bare invocation after a normal user
login is a selector, so choose direct login mode explicitly in a getty service.

On OpenRC or another init system, preserve a working login service and configure only
an unused VT using that distribution's service mechanism. The systemd unit above is
not an OpenRC service definition; this guide does not claim tested OpenRC integration.

## Roll back

Restore the saved override, or remove only the override created for this experiment.
If there were no other local changes, `sudo systemctl revert getty@tty2.service`
removes the local override. Then run `sudo systemctl daemon-reload` and
`sudo systemctl restart getty@tty2.service`. Verify the original login prompt works.
For recovery from a loop, follow [recovery](../recovery/).
