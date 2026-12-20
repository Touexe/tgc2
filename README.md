# tgc2

A small Telegram-bot-driven remote agent: build a self-contained Windows agent
that long-polls a private chat and can take a screenshot, run a shell command,
and download/upload files.

## Requirements

- Go 1.25+ on the build machine
- A Telegram bot token from @BotFather
- The numeric chat ID of the operator chat that is allowed to talk to the bot
- The target machine should be Windows (the agent targets Windows)

## Build

From the repository root:

```pwsh
go run ./builder -token "<bot token>" -chat-id "<chat id>"
```

This compiles `./agent` and writes `./agent.exe` by default.

Optional flags:

| Flag | Purpose |
|---|---|
| `-timezone <zone>` | Target zone baked into the agent. Default `Asia/Phnom_Penh` (+07:00). Accepts an IANA zone name with a fixed UTC offset (e.g. `Asia/Phnom_Penh`) or a fixed UTC offset spelling (`UTC+7`, `UTC-5`, `UTC+5:30`). |
| `-out <path>` | Output path for the agent binary (default `./agent.exe`). |
| `-obfuscate` | Build through garble (obfuscated symbols, encrypted literals, no build info). Requires garble installed. |

Example:

```pwsh
go run ./builder -token "<bot token>" -chat-id "<chat id>" -out .\agent.exe
```

## Run

Copy `agent.exe` to the target machine and run it:

```pwsh
.\agent.exe
```

On startup the agent:

1. Validates the baked-in token, chat ID, command addresses and timezone offset.
2. Checks that the machine's current local UTC offset matches the baked target offset.
   If it does not match, the agent exits silently with status `1`.
3. Otherwise it logs the polling start and begins long-polling the bot API.

## Commands

After a successful build the builder prints the current command list, e.g.:

```text
commands:
  /4441:146b:fe1:d5c6:845a:f126:ba5c:e600  screenshot
  /ce63:5c4e:abff:5e4f:56db:a8fb:1e39:ca23  shell
  /...                                      download
  /...                                      upload
```

Use those printed addresses in the authorized chat. Current commands:

- **screenshot** — capture the Windows desktop and send the image back.
- **shell** — run a command line through `%COMSPEC%` (`/C`) and reply with output.
  Example: `/<shell-address> dir C:\`
- **download** — send a local file to the authorized chat as a document.
  Example: `/<download-address> C:\path\to\file.txt`
- **upload** — attach a file to a Telegram message and put the upload command in
  the caption. Optional destination path as an argument; otherwise the file is
  saved in the agent's working directory.

## Tests

```pwsh
go test ./...
go vet ./...
```

## Security notes

- `agent.exe` contains the bot token, chat ID and timezone gate baked in, so it
  is intentionally excluded from the repository by `.gitignore`.
- Do not commit or share built binaries containing live tokens.
- Rotate the bot token via @BotFather before rebuilding if the old one was
  exposed.
