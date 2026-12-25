<p align="center"><img src="web/static/icon.svg" width="72" alt="Tabstop logo"></p>
<h1 align="center">Tabstop: Raycast AI alternative in Go</h1>
<p align="center">A self-hosted command shelf for teams: a keyboard palette, text commands, snippets, links and a command-line client.<br>Full source code: public site, user panel, team roles, billing, support desk and admin.</p>

![The bench with commands as keys, a text and its result](docs/screenshots/bench.jpg)

## What it does

Paste a text, press **Ctrl K**, type two letters, press **Enter**. Tabstop runs a named command on the text and shows the result next to it. A command is a chain of up to twelve steps that anybody can read before using it.

**What it is not:** Tabstop is a web app and a command-line tool. It is no launcher for the desktop, does not listen for a key outside its browser tab, does not open programs and does not see other windows. Browsers let a page read the clipboard only after a click, so there is a Paste button, and Ctrl V always works.

- **Palette** for the keyboard: search by parts of words, recent and frequent items first, a sum or a question right in the field. It works with input methods such as those for Japanese or Chinese, and has names and announcements for screen readers
- **Steps without a model**: clean up, change case, sort, number, filter, find and replace with patterns, JSON and CSV, Markdown tables, encode and decode, units, exact calculations, dates and time zones, house words, templates, counting
- **Steps that ask a model**, up to three in one command, with presets for the style. They need a connected model, and say so when there is none
- **Before and after**: your text stays until you replace it. Mark a part and only that part changes. See what changed, try again, undo
- **Values**: a command can ask for a text, a choice, a number or a date
- **Snippets** with dates such as “in three days”, values, the marked text and a place for the cursor
- **Links** with values that are encoded for the address. Only http, https and mailto work, and a value can never change the site
- **Own shelf and team shelf**: editors send a command for review, managers see exactly what changes and decide
- **Versions** with comparison and restore. When two people edit at the same time, the second one keeps the text and sees the difference
- **Import and export** as one readable JSON file, all or nothing
- **History** that only you can open, with a time limit, and a switch that turns it off and deletes it
- **Command-line client** for pipes and scripts

## A command

```
Release notes
1. Clean up            everything
2. Find and replace    pattern ^(\w+)(\([^)]*\))?:   with nothing
3. Keep or drop lines  drop ^(merge|bump|wip)\b
4. House words
5. Change case         Sentence case
6. House words
7. Arrange lines       drop repeated lines
8. Arrange lines       make bullet points
```

```
feat(app): loam sense shows the battery level        - LoamSense shows the battery level
fix: wifi reconnects after a power cut         →     - Wi-Fi reconnects after a power cut
bump version
```

## Placeholders

| Placeholder | Becomes |
| --- | --- |
| `{selection}` | the text on the bench, or standard input |
| `{text}` | what the step before made of it |
| `{clipboard}` | the second text field, or `--clip FILE` |
| `{argument name="tone" options="calm, brief"}` | a value that the person gives. `type="number"`, `type="date"` and `default="…"` are possible |
| `{date offset="+3d" format="D MMMM"}` | a date. Also `{time}`, `{datetime}` and `{weekday}` |
| `{name}`, `{uuid}` | the person who runs it, a random identifier |
| `{cursor}` | the place where you go on writing, in snippets |

Add `| trim`, `| upper`, `| lower`, `| json`, `| url` or `| quote` inside of the bracket to change a value. Write `\{` for a bracket that means nothing.

## Your text stays text

- Placeholders are filled once, from the command. Placeholders inside your text, a value or an answer of the model are left alone
- In a pattern, a filled value only matches itself. In a calculation, a value must be a number
- For a model, the command is the instruction. Your text and free values go in a separate message between random borders, as material. A model can still get it wrong or follow a text it should not, so read the result. It has no tools and cannot do anything but answer
- No step runs a program, reads a file or opens an address
- Texts can have 1 MB and results 2 MB. Rule steps stop after a few seconds, and patterns use an engine without exponential time

## In a terminal

```bash
go build -o tabstop ./cmd/tabstop
./tabstop login https://tabstop.example.com

# release-notes is part of the demo workspace
tabstop run tidy-list < names.txt
git log --format=%s -20 | tabstop run release-notes
tabstop snippet reply-later --arg who=Ines
tabstop link look-up-a-word --arg word=shelf
```

Results go to standard output and everything else to standard error. Exit codes: 0 done, 1 the command did not work, 2 wrong use, 3 the key is not accepted, 4 the server cannot be reached. The key comes from `TABSTOP_URL` and `TABSTOP_KEY` or from a file that the client refuses to use when others can read it. A key is never sent over plain http to another computer, and never follows a redirect.

The client was run and tested on Linux. It also compiles for macOS and Windows, but was not run there. On Windows it does not check who can read the file with the key.

## Screenshots

| Palette | Values for a snippet |
| --- | --- |
| ![Searching in the palette](docs/screenshots/palette.jpg) | ![A form for the values of a snippet](docs/screenshots/values.jpg) |

| Review of a change | Editor |
| --- | --- |
| ![A suggested change with the difference](docs/screenshots/reviews.jpg) | ![Steps of a command](docs/screenshots/edit.jpg) |

| Shelf | What changed |
| --- | --- |
| ![Own shelf and team shelf](docs/screenshots/shelf.jpg) | ![Steps and changes of one run](docs/screenshots/changes.jpg) |

| Public site | Administration |
| --- | --- |
| ![Home page](docs/screenshots/home.jpg) | ![Administration](docs/screenshots/admin.jpg) |

| Command line | Mobile |
| --- | --- |
| ![Keys for the command-line client](docs/screenshots/client.jpg) | <img src="docs/screenshots/mpalette.jpg" width="260" alt="The palette on a phone"> |

The company, its product and all texts in the demo workspace are invented. The screenshots were taken without a language model.

## Who can see what

| | Own shelf | Own history | Team shelf |
| --- | --- | --- | --- |
| The person | yes | yes | yes |
| Managers and owners | no | no | change it and decide about suggestions |
| Editors | no | no | use it, copy from it, suggest changes |
| Viewers | no | no | use it |
| Support and administrators in the app | no | no | no |

Whoever runs the server can reach the database, and texts in it are not encrypted. A suggestion shows its content to managers.


## Business features in every workspace

| Area | What is included |
| --- | --- |
| Public site | Home, features, pricing, about, FAQ, blog, contact, status, API docs, terms, privacy, sitemap |
| Accounts | Sign-up, sign-in, password reset, device list, rate limits |
| Teams | Several workspaces per user, email invitations, seat limits |
| Billing | Plans with enforced limits, invoices, manual payment approval, Stripe Checkout with signed webhooks |
| Support | Ticket threads between customers and staff |
| API | REST API, scoped keys (read-only or read and write), 120 requests a minute per key |
| Data | Search, filters and CSV export in every module |
| Administration | Users, workspaces, invoices, support desk, messages, blog, email log, audit log, settings |
| Live updates | Notifications over server-sent events |

## Roles

| Role | Access |
| --- | --- |
| Owner | Everything in the workspace, including plan and payments |
| Manager | Team shelf and reviews, team, API keys, model connection, activity log |
| Editor | Own shelf, suggestions for the team shelf, presets and house words |
| Viewer | Run commands, read and export |
| Support (platform) | Users and workspaces (read), tickets, contact messages |
| Administrator (platform) | The whole installation |

## Quick start

You need Go 1.27 or newer, or Docker.

```bash
git clone https://github.com/imranbru99/raycast-ai-alternative-source-code.git
cd raycast-ai-alternative-source-code
go run . -demo
```

Open http://127.0.0.1:8080 and sign in with `owner@demo.test` and `demo-pass-2026`. The same password works for `admin@`, `support@`, `manager@`, `editor@` and `viewer@demo.test`. The `-demo` flag is for local testing only.

### Production

```bash
cp .env.example .env
# set BASE_URL, ADMIN_EMAIL and ADMIN_PASSWORD in .env
docker compose up -d --build
```

Put a reverse proxy with HTTPS in front of port 8080 and set `TRUST_PROXY=true` in `.env`, so that limits count each visitor and not the proxy. The proxy has to add the visitor's address to `X-Forwarded-For`, and port 8080 should be reachable only through it. Back up the `data` volume: it holds the database and the encryption key.

## Connecting a language model

Only steps that ask a model and quick questions need one. Any endpoint that speaks the OpenAI chat format works, such as OpenRouter, Groq, vLLM, LM Studio or Ollama. The release checks used a stand-in server, so the quality of answers depends on the model that you choose.

Set it for the whole server with `LLM_BASE_URL`, `LLM_API_KEY` and `LLM_MODEL`, or per workspace under **Settings**. Keys are stored encrypted with AES-GCM.

To let workspaces use a model on a private address, set `ALLOW_PRIVATE_NETWORK=true`. It is off by default so that users cannot reach your internal network.

## Technology

- Go with the standard library HTTP server, router and templates
- SQLite in WAL mode through a pure Go driver, so there is no CGO and no separate database
- Server-rendered pages with a small amount of plain JavaScript, no front-end build step
- One binary with every template and asset embedded
- PBKDF2 password hashing, cross-origin request protection, content security policy, private-address blocking for outgoing requests

```
main.go              start-up and shutdown
internal/platform    accounts, roles, billing, support, administration, module engine
internal/agent       model client and network safety
internal/app         shelf, runs, reviews, history, import, client addresses
internal/recipe      placeholders, steps, links, calculator, comparison
cmd/tabstop          command-line client
web                  templates, styles, scripts
```

Run the checks with `go vet ./... && go test ./...`.

## Known limits

- One server process per database. SQLite suits small and medium teams, not multi-server clusters.
- Paid plans last one month and are renewed by a new payment. There is no automatic card renewal.
- The Docker files are provided as a starting point and were not run in the release checks.
- Stripe and email need your own accounts and keys. Test them with your credentials before launch.
- The terms and privacy pages are templates and need legal review.
- The app has English texts only. Commands work on text in any language, but “Sentence case” knows no names and sorting follows letter codes, not the rules of a language.
- Patterns have no look-ahead and no back references inside of the pattern.
- `tabstop login` shows the key while you paste it.
- Accessibility was checked with a keyboard and the accessibility tree of Chrome, not with a screen reader.
- The own shelf of a person who leaves stays in the database. Nobody can open it in the app.

## License

[MIT](LICENSE)

Tabstop is an independent project. It is not affiliated with or endorsed by Raycast. "Raycast" is a trademark of its owner and is used here only to describe what this project is an alternative to.

## Contact

Built and maintained by **Imran Ahmed**. For custom development, installation, integrations or a tailored version of this project:

- Contact: https://imrandev.bd/contact
- Website: https://imrandev.bd
- GitHub: https://github.com/imranbru99
