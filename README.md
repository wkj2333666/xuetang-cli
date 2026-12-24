# xuetang-cli

**Tsinghua Web Learning in your terminal.** Use `xt-cli` to see what’s due, read announcements, sync slides and check feedback. Give an agent the same tools with structured JSON and a built-in skill.

清华大学网络学堂命令行工具。用 `xt-cli overview` 一次查看作业截止时间、未读公告、新课件和进行中的问卷。支持课件增量同步、教务课表查询和命令行二次认证。内置 Agent Skill，提交作业前先预览，再由你确认。

[Install](#install) · [Quick start](#quick-start) · [Agent Skill](#agent-skill) · [Command reference](skills/xuetang-cli/references/commands.md) · [Releases](https://github.com/wkj2333666/xuetang-cli/releases)

## Why xt-cli?

- **One daily view.** Check pending homework, unread notices, new materials and active questionnaires with `xt-cli overview`. Follow up with course discussions, Q&A or the registrar calendar.
- **Resumable login.** Complete SMS, WeChat or TOTP verification in the CLI. A trusted profile keeps both the local and server-issued device fingerprints to reduce repeated 2FA prompts.
- **Predictable automation.** JSON responses, distinct exit codes and an embedded Agent Skill let agents resume an interrupted login or ask for confirmation before submitting homework.
- **One executable.** Release builds use `CGO_ENABLED=0` and bundle the skill in a single binary, statically linked on Linux. The clean-room Go implementation is MIT-licensed.

## Install

### Prebuilt binary

Download the archive for your system and `checksums.txt` from [GitHub Releases](https://github.com/wkj2333666/xuetang-cli/releases/latest). Compare the archive’s SHA-256 digest with its entry before extracting. Put `xt-cli` or `xt-cli.exe` on your `PATH`.

| Platform | Architectures | Archive |
| --- | --- | --- |
| Linux (`linux`) | `amd64`, `arm64` | `.tar.gz` |
| macOS (`darwin`) | `amd64` (Intel), `arm64` (Apple silicon) | `.tar.gz` |
| Windows (`windows`) | `amd64`, `arm64` | `.zip` |

### With Go

```sh
go install github.com/wkj2333666/xuetang-cli/cmd/xt-cli@latest
```

Make sure your Go binary directory is on `PATH`.

### From source

Use the Go toolchain specified in [go.mod](go.mod). In a POSIX shell, run

```sh
git clone https://github.com/wkj2333666/xuetang-cli.git
cd xuetang-cli
CGO_ENABLED=0 go build -trimpath -o xt-cli ./cmd/xt-cli
./xt-cli version
```

## Quick start

Sign in from your terminal and follow the verification prompts. Use the course list to find your course ID.

```sh
xt-cli auth login
xt-cli overview
xt-cli homework list --status pending --due-within 72h
xt-cli courses list
```

Replace `example-course` with a course ID or a unique name. Sync course materials into a directory you control.

```sh
xt-cli files sync --course example-course -o ./slides
xt-cli notices list --course example-course --unread-only
xt-cli calendar list
```

To review an assignment and preview a submission, replace `example-homework` with its ID and point `--file` at your work.

```sh
xt-cli homework show example-homework
xt-cli homework submit example-homework --file ./report.pdf --dry-run
```

**The preview does not submit your work.** Check the assignment, text and attachment. When ready to submit, replace `--dry-run` with `--yes`. Check `homework show` again for the recorded submission.

## Agent Skill

The executable embeds the [skill](skills/xuetang-cli/SKILL.md) and its [command reference](skills/xuetang-cli/references/commands.md). Inspect the instructions offline, then choose one installation target.

```sh
xt-cli skill print
xt-cli skill install --target codex
```

Other targets are `claude`, `agents` or a directory such as `./my-skills`. Keep `xt-cli` on the agent’s `PATH`. Reinstall the skill after upgrading to keep the instructions in sync.

Try asking *“Which assignments are due in the next three days? Include any unread announcements about schedule changes.”*

For scripts, start with `xt-cli auth status --json`, then run `xt-cli overview --json`. Check `ok` and the process exit code. Exit `4` means a second factor is required. The [authentication guide](skills/xuetang-cli/SKILL.md#login-and-two-factor-authentication) explains how to resume the challenge.

## Security and credential storage

- By default, session cookies and device fingerprints let the CLI reuse a login. The server may still require verification. Only trust devices you control.
- Passwords are saved locally only when you opt in with `--save-password`. For automation, inject `XT_CLI_USERNAME` and `XT_CLI_PASSWORD` through a private process environment. Supplying them this way does not opt in to saving the password.
- Local credential and session files use mode `0600` on Unix. These permissions restrict access without encrypting the contents. On Windows, keep the files in a directory private to your account.
- Keep credentials, TOTP secrets, session files, fingerprints and private course data out of logs, chats and issue reports. Use `--profile` to separate accounts and `xt-cli auth logout` to end a session.

## License and acknowledgements

xuetang-cli is an independent, clean-room Go implementation under the [MIT License](LICENSE). Thanks to [Harry-Chen/thu-learn-lib](https://github.com/Harry-Chen/thu-learn-lib) for the public Tsinghua Web Learning HTTP API reference. See [NOTICE](NOTICE) for dependency licenses and attribution.
