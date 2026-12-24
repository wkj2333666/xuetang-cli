# xuetang-cli (`xt-cli`)

[![CI](https://github.com/wkj2333666/xuetang-cli/actions/workflows/ci.yml/badge.svg)](https://github.com/wkj2333666/xuetang-cli/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/wkj2333666/xuetang-cli)](https://github.com/wkj2333666/xuetang-cli/releases/latest)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

**The Agent-Native CLI for Tsinghua Web Learning (清华大学网络学堂) — the AI Agent edition of Learn Helper.**

**面向 AI Agent 设计的清华大学网络学堂命令行工具，打通“查 DDL → 读公告 → 同步课件与作业 → 本地阅读/编码 → 预览确认并提交”全流程自动化。**

[Why Agent-First?](#why-agent-first) · [End-to-End Automation](#end-to-end-agent-automation) · [Install](#install) · [Agent Skill](#agent-skill) · [Quick Start](#quick-start) · [Command Reference](skills/xuetang-cli/references/commands.md) · [Releases](https://github.com/wkj2333666/xuetang-cli/releases)

---

## Why Agent-First?

Traditional browser extensions like Learn Helper are built for human clicking inside a browser. **`xt-cli` is designed from the ground up for AI Agents** (Claude Code, Codex, Antigravity, Cursor, OpenCode, Hermes, etc.) and terminal workflows:

- **End-to-end coursework automation (全流程自动化闭环)**: Agents can monitor deadlines, sync lecture slides & assignment attachments straight into your workspace, read them, help draft/code solutions, preview the exact upload via `--dry-run`, and submit with `--yes` once you approve.
- **Built-in Agent Skill (`go:embed`)**: The single binary embeds [SKILL.md](skills/xuetang-cli/SKILL.md) and [references/commands.md](skills/xuetang-cli/references/commands.md). Install the exact matching skill offline with one command (`xt-cli skill install`).
- **Structured JSON & semantic exit codes**: Non-TTY invocations default to a strict JSON envelope (`ok`, `data`, `meta`, `error.{code,message,retryable,hint,details}`) paired with semantic exit codes (`0` OK, `2` usage/confirmation, `3` auth, `4` 2FA, `5` captcha, `6` retryable network, `7` not found/ambiguous course).
- **Token-efficient parsing & fuzzy course lookup**: Automatically decodes Base64, HTML entities, and Web Learning's legacy prefixes into clean plain text (pass `--raw-html` only when needed). Pass Chinese/English course name substrings to `--course` without hunting for raw `wlkcid` IDs.
- **Dual-mode, 2FA-resilient authentication (彻底解决频繁二次认证)**:
  - **Human terminals**: `gh auth login`-style interactive wizard (choose WeChat / SMS / TOTP → send code → verify with retry → trust device).
  - **AI Agents & headless automation**: Non-interactive resumable 2FA state machine (exit `4` → `auth 2fa send` → `auth 2fa verify --trust --json`), plus optional TOTP automation.
  - **Dual-fingerprint stability**: Persists a non-drifting local `fingerPrint` alongside the server-issued `fingerGenPrint` (`browser_fp`) and sends `fingerPrint`, `fingerGenPrint`, and `fingerGenPrint3` across both password login and `checkSingle`.
- **Single static binary, zero runtime dependencies**: Pure Go (`CGO_ENABLED=0`, no keyring daemon, no browser extension, no Node/Python runtime). Runs identically on desktop, SSH, Docker, cron, and sandboxed Agent environments.

---

## End-to-End Agent Automation

Once `xt-cli` and its skill are installed, you can hand full workflows directly to your AI Agent:

| Workflow | What you ask your Agent | What `xt-cli` automates behind the scenes |
| --- | --- | --- |
| **Daily DDL Briefing (每日早报)** | *"总结一下最近 3 天要交的作业、未读重要公告和下周课表"* | `xt-cli auth status --json` → `xt-cli overview --days 3 --json` → `xt-cli calendar list --json` |
| **Slide Sync & Study Notes (同步课件并总结)** | *"把人工神经网络的新课件拉下来，帮我整理这周的复习提纲"* | `xt-cli files sync --course 人工神经网络 -o ./slides --json` → Agent reads synced PDFs/slides locally |
| **Homework Pipeline (读题 → 写作业 → 安全提交)** | *"拉取最新实验作业要求和附件；写完后先给我预览，我确认后再提交"* | `xt-cli homework show` → `homework download` → local work → `homework submit ... --dry-run --json` → **human approval** → `homework submit ... --yes --json` → `homework show --no-cache` |
| **Feedback & Grades (查批改与评语)** | *"看看哪些作业出分了，把老师评语和批改附件整理给我"* | `xt-cli homework list --status graded --json` → `homework show` / `homework download --part grade` |
| **Resumable 2FA Handoff (无感处理二次认证)** | Session triggers 2FA mid-workflow | Exit `4` (`DOUBLE_AUTH_REQUIRED`) → `xt-cli auth 2fa send --method mobile --json` → ask user for 6-digit code → `xt-cli auth 2fa verify --method mobile --code <CODE> --trust --json` → auto-resume original task |

> **Built-in safety gate for writes**: `xt-cli homework submit` refuses to upload without `--yes` (returning exit code `2` / `CONFIRMATION_REQUIRED`) and provides `--dry-run` so Agents always present the exact homework ID, text summary, and attachment size for explicit human approval first.

---

## Install

### 1. Prebuilt binary (recommended)

Download the archive for your OS/architecture and `checksums.txt` from [GitHub Releases](https://github.com/wkj2333666/xuetang-cli/releases/latest), verify the SHA-256 checksum, and place `xt-cli` (or `xt-cli.exe`) on your `PATH`.

| Platform | Architectures | Archive |
| --- | --- | --- |
| Linux (`linux`) | `amd64`, `arm64` | `.tar.gz` |
| macOS (`darwin`) | `amd64` (Intel), `arm64` (Apple Silicon) | `.tar.gz` |
| Windows (`windows`) | `amd64`, `arm64` | `.zip` |

### 2. With Go

```sh
go install github.com/wkj2333666/xuetang-cli/cmd/xt-cli@latest
```

### 3. From source

```sh
git clone https://github.com/wkj2333666/xuetang-cli.git
cd xuetang-cli
CGO_ENABLED=0 go build -trimpath -o xt-cli ./cmd/xt-cli
./xt-cli version
```

---

## Agent Skill

The `xt-cli` executable bundles the official Agent Skill (`SKILL.md` + `references/commands.md`) offline. Install it into your agent's skill directory with one command:

```sh
# Built-in targets
xt-cli skill install --target claude   # ~/.claude/skills/xuetang-cli
xt-cli skill install --target codex    # ~/.codex/skills/xuetang-cli
xt-cli skill install --target agents   # ~/.agents/skills/xuetang-cli

# Or any custom agent skill directory (e.g., Antigravity, Cursor, OpenCode, Hermes)
xt-cli skill install --target ~/.gemini/config/skills
xt-cli skill install --target ~/.cursor/skills
xt-cli skill install --target ~/.config/opencode/skills

# Inspect the embedded skill text directly
xt-cli skill print
```

Keep `xt-cli` on the agent's `PATH`. Upgrade anytime with `xt-cli update` (verifies SHA-256 against `checksums.txt`), then re-run `xt-cli skill install` to keep instructions aligned with new flags.

---

## Quick Start

### Interactive terminal login (`gh`-style)

Run `xt-cli auth login` in your terminal. If two-factor authentication is required, the interactive wizard walks you through choosing WeChat / SMS / TOTP, sending the code, verifying, and trusting the device:

```sh
xt-cli auth login
xt-cli auth status
```

### Everyday commands

```sh
# Daily overview: pending homework, unread notices, new files, ongoing questionnaires
xt-cli overview
xt-cli todo --days 7

# Courses, homework, notices, and registrar calendar
xt-cli courses list
xt-cli homework list --status pending --due-within 72h
xt-cli notices list --course example-course --unread-only
xt-cli calendar list --from 20260907 --to 20260920

# Incremental sync of course materials to a local folder
xt-cli files sync --course example-course -o ./slides

# Safe homework submission: always preview with --dry-run first, then confirm with --yes
xt-cli homework show example-homework
xt-cli homework submit example-homework --file ./report.pdf --dry-run
xt-cli homework submit example-homework --file ./report.pdf --yes
```

### Agent / script JSON mode

```sh
xt-cli auth status --json
xt-cli overview --json
xt-cli homework list --course example-course --status pending --json
```

See [skills/xuetang-cli/references/commands.md](skills/xuetang-cli/references/commands.md) for the complete command tree, global flags, JSON schemas, exit codes, and environment variables.

---

## Security & Credential Storage

- **No password stored by default**: `xt-cli` persists only your session cookies and dual device fingerprints (`fingerPrint` + `fingerGenPrint`). Passwords are written to disk only if you explicitly opt in with `--save-password`.
- **Zero-CGO private local storage**: Profile files live under XDG/OS config & state directories (`~/.config/xt-cli`, `~/.local/state/xt-cli`) with strict `0700` directory / `0600` file permissions on Unix (atomic temp-file write + rename).
- **Environment injection for headless automation**: Supply `XT_CLI_USERNAME`, `XT_CLI_PASSWORD`, and optionally `XT_CLI_TOTP_SECRET` via private process environment variables without writing secrets to disk.
- **Multi-profile isolation**: Use `--profile <name>` to separate accounts or environments, and `xt-cli auth logout [--clear-finger]` to clear local state.

---

## License & Acknowledgements

`xuetang-cli` is an independent, clean-room Go implementation released under the [MIT License](LICENSE).

- Thanks to [Harry-Chen/thu-learn-lib](https://github.com/Harry-Chen/thu-learn-lib) (MIT License) for its public Tsinghua Web Learning HTTP API reference.
- No code is copied from or dependent on `Learn-Helper`.
- All direct and transitive Go dependencies use permissive OSI licenses (MIT, Apache-2.0, BSD-2-Clause, BSD-3-Clause). See [NOTICE](NOTICE) for full attribution.
