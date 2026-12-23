---
title: Diagnose a failure
weight: 60
---
# Diagnose a failure

Record the binary version, build variant, operating system, invocation and smallest
failing config. Development builds use `gocdm version`; published v0.0.26 uses
`gocdm -version`. Run the read-only doctor before changing login services. Review output for personal information and credentials before sharing.

| Symptom | Check and next action |
| --- | --- |
| `requires root privileges` with `-login` | From an already-authenticated shell, use `-mode=user`; getty login mode belongs to the administrator's direct console service. |
| `cannot run inside ... graphical ...` or `SSH` | Use user mode in an existing session. Test direct login on a spare real VT. |
| `interactive TTY` | Launch from an interactive terminal; use `-dry-run` only for planning without one. |
| `conflicting mode flags` | Select one mode; `-login=false` explicitly requests user mode. |
| No sessions or a missing desktop | Install the desktop, check its `.desktop` Exec/TryExec and Hidden/NoDisplay fields, or provide aligned config arrays. |
| `startx` or another required tool missing | Install the tool appropriate to that session; external `dialog` is unnecessary. |
| Authentication rejected | Verify a PAM-enabled build and the intended service; inspect the distribution's authentication logs. Preserve account and MFA policy. |
| Session environment cannot be built | Check canonical account data and the configured PAM service's environment modules. Put distribution environment settings in PAM policy. |
| logind registration is missing or incompatible | Read the originating getty journal. Compare the session owner, type, seat and VT against the selected account and login terminal. PAM authentication can succeed before registration fails. |
| Xorg exits after login | Inspect the originating terminal, the most recent Xorg log, and any configured `startxlog`. Direct X11 keeps the getty VT and adds `-keeptty`. Check any explicit `xtty` against the login VT. |
| Runtime directory or D-Bus absent | Check PAM/logind/elogind and the desktop session setup; a directory created by hand is not a replacement for a managed runtime session. |
| Saved state ownership/symlink refusal | Inspect `~/.config/gocdm` and `state.json`; repair only the specific confirmed owner/path after checking for symlinks. GoCDM will not recursively chown the tree. |
| Home unavailable | Check the account's home and access rights. The development launcher warns when falling back to `/`. |
| Login loop | Use the recovery console and follow [recovery](../recovery/). |

## Run the health report

`gocdm doctor` assesses the current context and configuration. Run it from a
graphical terminal to assess user mode, or request the intended getty configuration
explicitly. An ordinary terminal cannot verify the terminal ownership or PAM
registration of a future getty login.

```sh
gocdm doctor
gocdm doctor --mode=login --config /etc/gocdmrc
gocdm doctor --mode=login --pam-service=login --json
gocdm doctor --mode=login 2>&1 | wl-copy
```

Use `--config` only when the file is present and intended for that mode. With no
explicit path the command checks the usual configuration sources or built-in
defaults. Text and JSON go to standard output. To save a copy, redirect output
to a caller-selected directory.

Findings have a stable ID, severity, validation stage and evidence. Warnings
identify possible trouble and leave applicable operations available. Unavailable
and not-checked findings identify evidence that this execution context could not
supply. A missing logind seat can be expected with a different seat manager.
The command exits **0** when the report contains no error findings, **1** for
confirmed errors or a report write failure, and **2** for invalid options.

## Read preparation diagnostics

On development builds, `-debug-env` emits JSON during actual session preparation.
It reports the mode, session kind, numeric account IDs and their source. Known
environment names report presence, duplicates and limited syntax checks; values
and unknown names are withheld. `relative_path` or `control_characters` can help
locate a malformed setting without printing its contents.

These checks do not establish that a runtime directory, D-Bus session or desktop
is usable. Inspect the relevant session logs as well. Numeric IDs and configuration
paths can still be personal information; review the report before sharing it.

For systemd getty tests, inspect `journalctl -u getty@tty2.service` from your recovery
session. In a successfully launched desktop, inspect `loginctl session-status` and
`loginctl list-sessions`. On other systems use the equivalent PAM/session logs.

If a PAM challenge fails, record the stage and the service name. Prompt text
and ordering come from the configured PAM modules. An expired account cannot
start a session. A password change requires the configured password stack to
complete successfully. Keep responses private when reporting a failure in the
[issue tracker](https://github.com/arran4/gocdm/issues).
