---
title: The tunnel
description: >
  How an agent that runs elsewhere reaches the tools of ad mcp on a
  person's machine through a relay, and why it is made so.
---

# The tunnel

How an agent that runs elsewhere reaches the tools of `ad mcp` on a
person's machine, and why it is made so. How to use it is
[With an agent](agent.md), and what it means for whose accounts they are
is [security.md](security.md).

Status: built, with `adrelay` and every `ad tunnel` command, and a relay
runs at `relay.adfile.dev`. Pairing is proven by tests that play the
agent. Nothing here is a released contract yet.

An agent that runs in somebody's cloud (a chat in a browser, a phone) can
reach an MCP server only at a public address. The campaigns' configuration
and the platforms' credentials are on a person's machine and stay there.
The tunnel joins the two: the person's `ad` dials out to a relay, the agent
talks to the relay, and the relay passes messages between them.

    agent ──HTTPS──▶ relay ◀──WebSocket── ad tunnel ──▶ ad platforms
           (MCP)                (this document)

## The parts

- **`ad mcp`** is an MCP server for an agent on the same machine, on
  standard input and output or, with `--listen`, over HTTP at a loopback
  address. It needs no relay and no pairing.
- **`ad tunnel serve`** is the same server, reached through a relay at
  the relay's address, which it prints. It serves until it is stopped
  and asks nothing once it runs. `ad tunnel pair`, `allow` and `forget`
  are commands that end, run beside it.
- **`adrelay`** is the relay, a command of its own (`cmd/adrelay`). It is
  an MCP endpoint and an OAuth authorization server for agents, and a
  WebSocket endpoint for tunnels. Anyone may run one; `--relay` names it.

The relay knows nothing about adfile's tools. It checks who a request is
from and passes the request on. Everything an agent can do is decided by
the `ad` at the other end.

## Principles

- **Credentials never cross.** The relay sees MCP requests and their
  answers: plans, statistics, configuration. It never sees a platform's
  secret, and it does not store or log message bodies.
- **The running tunnel is the consent.** Nothing reaches the machine while
  `ad tunnel serve` is not running. Stopping it is the off switch.
- **The machine is the authority.** Which agents are paired is recorded by
  `ad`, beside the machine's key, and which of them may enter a project by
  the project. The relay keeps no record of grants, so a relay that is
  restarted, or replaced by another with the same signing key, loses
  nothing.
- **No accounts.** A tunnel is known by its key. Nobody signs up.
- **The protocol knows no adfile.** `internal/tunnel` and
  `internal/relay` are to be a library of their own some day, for any
  MCP server behind a relay: they are given a key, the names of what is
  served and a question to ask of a grant, and know neither a profile
  nor a project nor a tool. What asks a person is the command's.
- **What changes an account is agreed to at the terminal, once.** At the
  pairing a person is asked, of its own, whether the agent may also
  apply, and it may not unless they type a phrase that says it may
  spend money, which no key pressed out of habit does. The answer is
  kept with the grant, and pairing again changes it. An agent that may
  applies the plan it was shown and no other, by the plan's id, as
  `ad apply` would: what the plan removes is removed for good. Each
  apply is not asked at the terminal: a person who works through an
  agent is not at it, and the agent asks them where they are.

## Identities

**The machine's key.** An Ed25519 key pair, made the first time
`ad tunnel serve`, `pair` or `url` runs and kept in
`~/.config/adfile/tunnel.key`, beside the profiles and of none of them.
The public key is the tunnel's identity. A new one would orphan every
token bound to the old; no command makes one yet.

- A profile is what a project reaches the platforms with, and what a
  relay knows is the machine. So an agent has one connector for a
  machine, and one `ad tunnel serve` serves projects of several
  profiles.
- The key is not encrypted: it is a file its owner alone reads, as an
  SSH key is, since what it opens is less than what is beside it. It
  lets one stand in for the machine at a relay, and holds no platform's
  credential. So `pair`, `allow` and `forget` open no settings
  and ask nothing.
- The settings of every profile that is served are opened when `serve`
  starts and not at a project's first request, so that a wrong
  passphrase is known then. Each passphrase is asked for by the file's
  name, and none is tried on another's file. With no terminal,
  `ADFILE_PASSPHRASE` is every profile's.

**An endpoint.** One MCP server behind a key, which an agent has as one
connector: the key and a name, which is a list of words in order. Its
id is a hash of the two (SHA-256 of the key and the name's words, each
with its length; the first 16 bytes, in base32, 26 characters).

- A relay has one address for all of them, `/mcp`: an agent's token
  says which endpoint it reaches, and the token is of the endpoint of
  the machine the agent's pairing code was typed at. So one address is
  written in a guide and in a list of connectors, and nobody looks up
  their own.
- An endpoint has an address of its own too, `/mcp/<id>`, for what is
  to be reached apart: an agent that asks there is let in to that
  endpoint alone, and a token of another is refused. `ad` gives nobody
  that address. An agent keeps a connector by its address, so two
  machines of one person are two connectors at one address under the
  relay's, or one each at their own.
- A hash, and not the two written out: an address has one shape
  whatever is behind it, nobody who has it sees the name, and the
  relay holds no list, as whoever serves or pairs says the key and the
  name and the relay makes the id again.
- `ad` has one endpoint of a key, named `adfile`. The protocol has no
  servers within a server, and a connector for each project would be a
  connector to add and a pairing for each, with the same tools in every
  one. So every tool takes `project`, the name the project's
  `adfile.yaml` says, and `list_projects` names them. The agent has the
  name and no path.

**A grant.** One paired agent of one key: an id the CLI makes at
pairing, with the agent's client id and the name it gave then, which is
its own word and so is shown beside the id and never in place of it.

- The grants of the key are kept beside it, in `tunnel.yaml`, in the
  clear: a grant lets in only who has the token the relay signed for it
  and for this key's endpoint, so the file is no credential.
- Which of them may enter a project, and the gated tools each may call
  there (`allow`, which is `apply` or nothing today), is in the same
  file, under `projects`, by the project's directory and with its name.
  A grant the key no longer has enters nothing, whatever is kept of a
  project.
- It is in no file of the project's, because who is trusted with a
  thing is not the thing's to say: a project's directory is where an
  agent on the machine works and writes, and a copy of it would carry
  what it was allowed. Git takes `safe.directory` from no repository's
  own configuration, and direnv keeps what `direnv allow` said under
  the home directory, for the same reason.
- So a project that was moved or named anew lets nobody in until
  `ad tunnel allow` is run there again, and neither does another
  project that is where one was. What is kept of a directory that is
  gone is left: it lets nobody in, and a drive that is not there today
  is not a project that was deleted. `ad tunnel serve` says which of
  the projects it serves lets nobody in while agents are paired.
- A project's `.adfile/` keeps the profile it is worked on with, which
  is a setting and moves with the directory. No tool of the agent's
  reaches it.
- `ad tunnel pair` lets the agent in to the project it is run in, and
  `ad tunnel serve --pair-code` to the projects it serves, with one
  answer for them all. `ad tunnel allow <host>...` lets the grants the
  key has of an agent in to another project, asks as the pairing does
  and reaches no relay, so the agent keeps its connector and its token.
  `ad tunnel forget <host>...` takes a project's back, and with `--all`
  the key's.
- A tunnel that runs reads the grants again where their file was
  written since, at an agent's next request, so each of these reaches
  it with no restart.

**An access token.** A value the relay signs with its own secret, opaque
to the agent: the number of the relay's key, the endpoint's id, the
grant's id and when it expires, and an HMAC of them, in base64. Only the
relay reads it, so it has no standard's format.

- The signature covers the relay's host, so a token is good at no other
  relay, and reaches no other endpoint than the one it names.
- The relay checks the signature, the expiry and the endpoint on every
  request; the CLI checks that it still has the grant.
- The key's number lets a relay change its key and still take the
  tokens of the one before.
- It lasts 30 days, and then the person pairs again. There are no
  refresh tokens: the spec would have tokens short-lived so that a grant
  taken away stops working soon, and here the CLI checks the grant on
  every request, so it stops at once. If they are ever added, the record
  that rotating them needs is kept by the CLI, never by the relay.

## What a grant may call

A server the tunnel did not write knows nothing of grants, so the one
thing that holds for any server is the name of the tool that is called.

- An endpoint is given `Allows`, asked of each `tools/call` with the
  grant, the tool's name and its arguments. The arguments are asked
  with the name because what a grant may call is a project's, which
  they name.
- A call it does not allow never reaches the server and is answered as
  a tool that failed, with a text that says the grant does not allow
  the tool.
- The list of tools is passed as the server gives it, so an agent sees
  one list whatever it may call, and a model is told why a call was not
  made. Resources and prompts are not asked about.
- `ad` has its own tools, so a tool is every agent's unless it is gated
  (`gatedTools`, which is `apply`), and a grant names the gated ones it
  may call, by what the person answered at the pairing or to
  `ad tunnel allow`. A new tool that only reads needs no grant written
  again. A program that serves another's server would keep the reverse:
  the names a grant may call.
- `ad mcp` has no grant: `--allow-apply` is its whole answer.

## Pairing

The agent side is MCP's authorization, which is OAuth 2.1 with PKCE
([spec](https://modelcontextprotocol.io/specification/2026-07-28/basic/authorization)).
The page a person is sent to for consent is where the code is shown.

1. The agent posts to the relay's address, `/mcp`, with no token. The
   relay answers 401 with
   `WWW-Authenticate: Bearer resource_metadata="…"`.
2. The agent's client reads the protected resource metadata, which is
   of the address it asked at, and the authorization server metadata,
   both served by the relay, and opens `/authorize` in the person's
   browser with that address as the `resource` (RFC 8707).
3. The page shows the agent's name, the host of its redirect URI, and a
   pairing code, and waits. A code is 8 characters of an alphabet without
   look-alikes, and is good for one use and for 5 minutes.
4. The person runs `ad tunnel pair --code <code>`, one of the two
   commands the page names under the code, which posts the code to the
   relay with the name of its endpoint, signed by the machine's key.
5. The relay answers which agent the code belongs to, and from then the
   code is of this machine's endpoint. Where the agent asked at an
   endpoint's own address and it is another's, the relay says so. The
   CLI shows the name and the redirect host and asks yes or no.
6. On yes, the CLI makes a grant and saves it. The relay redirects the
   browser back to the agent with an authorization code, and the agent
   exchanges it for an access token bound to this endpoint and grant.

The code is never shown in the chat: the model and the transcript would
read it.

Why the code goes from the browser to the terminal, and not the other way:

- A code guessed from somebody's own `ad tunnel` pairs a stranger's agent
  with the guesser's accounts. In the other direction a guessed code would
  give the guesser's agent somebody else's accounts.
- The person whose accounts they are is the one who acts, and step 5 shows
  them what they are pairing with. A person talked into typing a
  stranger's code is stopped only there, which is why it names the
  agent and is not skipped.

**The two posts.** Pairing is over HTTPS and no part of the tunnel's
connection, so a tunnel that runs is not touched and one need not run.
A prompt where the tunnel runs was lost among its logs.

- `POST /pair` has the code and is answered with the agent's client id,
  its name, the host it answers at, and a nonce. `POST /pair/answer`
  has the code, the nonce and the grant, or none.
- Each has the machine's key, the name of its endpoint, its algorithm
  and a signature of the relay's host, the path, the endpoint's id, the
  code, the grant and the nonce, under a context of its own.
- The nonce is the relay's, one for a pairing and the same however
  often the code is said, so an answer kept from an earlier pairing is
  of none that comes after.
- A code is the key's that claimed it first and no other's.
- What the relay does not take is answered with a `reason`: `code`
  (404), `codes` (429, after 5 codes of no agent from one key in 5
  minutes), `proof` (401), `algorithm` (400). A key costs nothing to
  make, so that count stops a mistake and no attacker: the limits by
  address are for that.
- The page asks the relay every second and a half whether it may send
  the person back. A command that is stopped at its question answers no
  first.
- `ad tunnel serve --pair-code` asks the person first, dials the relay,
  and tells it their answer once the relay passes requests here, so
  that the agent is answered from its first.

**The machine says which endpoint the token is of**, by claiming the
code: an agent that asked at the relay's address, or named no
`resource`, is paired with whatever endpoint the machine names. One
that asked at an endpoint's own address said which it wants, and the
relay holds the machine that claims the code to it. There is one
authorization server for all endpoints: one for each would need an
issuer with a path, which agents find in several ways.

**Whom a relay pairs with** is `adrelay --agents`: the hosts of client
ids or globs of them, `claude.ai,chatgpt.com` by default.

- A pattern is of a whole host, in any case: `chatgpt.com` is not
  `notchatgpt.com` nor `a.chatgpt.com`, and no agent has a shorter name
  than its host.
- Agents are identified by Client ID Metadata Documents only, which is
  where the name on the page comes from. There is no Dynamic Client
  Registration.
- The document is fetched over https from a public address only, with
  no redirect followed, 64 KiB and 5 seconds at most, and is not
  cached. So a relay is never made to ask an address a stranger chose.
- Where an agent's document has an http address of the machine itself
  (`127.0.0.1`, `[::1]`, `localhost`), the request may name any port of
  it, as RFC 8252 (7.3) has it; everything else is letter for letter.
  Codex needs that: its document has `http://127.0.0.1/callback`, and
  it listens on a port of the day.
- A machine has no such list: the person is shown the agent and asked.

**The pairing page** is one embedded page with no script but the one
that waits for the pairing to end. It loads nothing: its colours are
the project's, written into it, and its fonts the system's.

## The tunnel's connection

`ad tunnel serve` opens a WebSocket to `wss://<host>/tunnel`. Each
message is one JSON object in a text frame, with a `type`.

Opening:

| From  | Message | Fields |
| ----- | ------- | ------ |
| relay | `hello` | `nonce`, `version` |
| CLI   | `auth`  | `algorithm`, which is `ed25519`; `key`, the public key; `endpoints`, the names of what is served, each a list of words; `signature` over the algorithm, the host the CLI dialed, the nonce and the endpoints' ids |
| relay | `ready` | |

At any time the relay may end the connection with `bye` and a `reason`:
`version`, `algorithm`, `proof`, `endpoint`, `replaced`, or `codes`.

- A name is of 8 words at most, each of 1 to 128 bytes, and a connection
  serves 64 endpoints at most; a relay says `endpoint` of what is not
  so, and of a connection that names none.
- The tunnel names its key's algorithm so that a key of another, as
  ML-DSA when Ed25519 is no longer enough, is a new name and no new
  protocol. A relay that does not take it says `algorithm`.
- The signature covers the host so that a relay somebody was pointed at
  cannot pass the proof on to another relay and stand in for the tunnel
  there.

Requests:

| From  | Message    | Fields |
| ----- | ---------- | ------ |
| relay | `request`  | `id`, `endpoint`: the id of the one asked, `grant`, `message`: the agent's JSON-RPC request, as sent; `protocol`: the revision its header named, if any |
| CLI   | `notify`   | `id`, `message`: a notification about that request |
| CLI   | `response` | `id`, `message`: the JSON-RPC response, which ends the request; no `message` where the agent's was a notification |
| CLI   | `refused`  | `id`: the CLI does not have the grant, which ends the request |
| relay | `cancel`   | `id`: the agent closed its connection |

`id` is the relay's, one per request in flight; JSON-RPC ids are the
agent's and pass through untouched, so two agents may use one at a time:
the CLI answers each request with an MCP session of its own. A `request`
whose `grant` the CLI does not have is `refused`, and the relay tells the
agent to pair again.

- **One connection per endpoint.** A connection that serves an endpoint
  another has replaces that one whole, which is told so and exits. So a
  tunnel that comes back takes over from the connection it lost, which
  the relay may not know is gone yet. Refusing the second was weighed
  and left: it is safe only with a probe of the first, a wait and a
  reason more, and who starts a second has the key.
- **The first connection must be made**, and a relay that is not there
  ends the command: the name was written wrong. Only a connection that
  was made is made again, after a second at first and no more than half
  a minute, with the key proven again. A relay that says `replaced` or
  `proof` ends the command too.
- **The WebSocket is one way to carry the messages**, in a package of
  its own, `internal/tunnel/ws`, with `github.com/gobwas/ws`. Frames are
  read by the library's `wsutil.Reader`, which has the rules of them and
  answers pings and closes. A message is at most 4 MiB, a limit set on
  the reader and not for the whole program. A frame is written in one
  write from a buffer that is used again.
- **Pings** are sent every 30 seconds, and either end takes a
  connection that said nothing for 90 to be gone.
- **`--relay` is the relay's URL**, `https://relay.example`, and
  `http://` for one without TLS, as one tried on the same machine: a
  flag named for a host would not say whether a port or a scheme may be
  written.

## The agent's connection

The relay is an MCP server over Streamable HTTP as revision 2026-07-28
has it: every request is its own POST to `/mcp`, there are no
sessions, and the server sends no requests of its own
([spec](https://modelcontextprotocol.io/specification/2026-07-28/basic/transports/streamable-http)).
That is what lets a relay be this simple: one POST is one `request` down
the tunnel.

- With a `response` alone, the relay answers with `application/json`.
  With a `notify` first, it answers with an event stream and ends it
  with the response.
- The agent closing the connection is a `cancel`.
- The relay validates the `Origin` header, the protocol version header
  and the token before anything is passed on. It does not compare the
  `Mcp-Method` and `Mcp-Name` headers with the message, as it routes by
  neither.
- The protocol is the official Go library's,
  `github.com/modelcontextprotocol/go-sdk`, at both ends. The tunnel
  carries messages to it by implementing its `Transport`.

**Both eras of the protocol, and no session in either.** Neither of the
two agents most used says it speaks the latest revision (see the open
questions), and a client of an earlier one fails against a server of the
latest alone.

- The relay speaks 2026-07-28 and, of the earlier ones, those whose
  transport is a POST for a request: 2025-11-25, 2025-06-18 and
  2025-03-26.
- An earlier revision begins with a handshake, `initialize`, and may
  keep a session. Here it gets no session id, so each of its requests
  is still one POST passed on by itself, and the relay keeps nothing.
- The CLI answers the handshake, and answers what follows as a server
  without sessions does: with the handshake taken as done, in the
  revision the request's header names.
- A `GET`, which an earlier revision may open a stream with, is answered
  405. A revision that is none of these is refused as the spec says.
  Several requests in one POST, which only 2025-03-26 had, are refused.

Endpoints:

| Path | What |
| ---- | ---- |
| `POST /mcp` | the MCP endpoint, of the endpoint the token names |
| `POST /mcp/<id>` | the same, of one endpoint alone |
| `GET /.well-known/oauth-protected-resource/mcp`, and with `/<id>` | where the authorization server is |
| `GET /.well-known/oauth-authorization-server` | its metadata |
| `GET /authorize` | the pairing page |
| `POST /token` | authorization code for access token |
| `GET /tunnel` | the WebSocket for `ad tunnel serve` |
| `POST /pair` | a machine claims a pairing code |
| `POST /pair/answer` | the machine's grant for the code's agent, or none |
| `GET /healthz` | that the relay serves, for what watches it |

What an agent is answered at `/mcp`, and at `/mcp/<id>`:

| Status | For |
| ------ | --- |
| 401, with where to begin | no good token, a grant the machine no longer has, and at `/mcp/<id>` a token of another endpoint |
| 404 | at `/mcp/<id>`, what is no id |
| 400, with the protocol's error | another revision |
| 403 | a page of a browser |
| 413 | a message over 2 MiB |
| 200, with an error of the relay's own | a tunnel that is away or late |

## When the tunnel is away

The pairing outlives the connection.

- **The token stays good.** A 401 would send the agent to pair again,
  and a tunnel is away whenever a laptop sleeps or the command is
  stopped for a minute. The relay cannot tell that from a machine that
  will not come back.
- **It is an error a model reads, and no 502.** An agent that is
  answered 502 takes the server for broken, drops its tools and shows
  nobody what the body says. So a request is answered 200 with a
  JSON-RPC error of the relay's own (-32010, and -32011 for a tunnel
  that is connected and does not answer in time), whose message says
  what the person is to do: run `ad tunnel serve`, or add the
  connector again and pair it where what runs is on another machine.
- **The call of a tool is answered as a tool that failed** (`isError`),
  with the same message, as that is what a model is given for certain.
  A notification, which has no response, is answered 502 or 504.
- **A token ends** when it expires, when its grant is forgotten, or
  when the machine's key is replaced.

## The relay

**It keeps nothing on disk.** In memory: the tunnels connected now, the
pairing codes waiting to be typed (5 minutes) and the authorization
codes waiting to be exchanged (1 minute and once), 10,000 of each at
most. A relay that restarts loses them and nothing else: tokens it gave
stay good. A relay is therefore one process; running several needs
those tables shared, which is not designed.

**Its keys are never on its command line.** `token-keys`, the
`id:secret` pairs a token may be signed with, is read from the
environment (`ADRELAY_TOKEN_KEYS`) or from a systemd credential, a file
named after the flag in `$CREDENTIALS_DIRECTORY`; a credential that
names no flag is refused. A secret is 32 bytes or more.
`token-signing-key`, the number of the key that signs new tokens, is no
secret, as every token says it: it is a flag, and is read from the
environment too (`ADRELAY_TOKEN_SIGNING_KEY`), so that it may be set
where the keys are. A relay does not start without both.

**It speaks HTTP without TLS**, and what faces the network before it has
the certificate. Its `--hostname` is the name it is reached at, which
the tunnels' proofs are of.

**Limits are by address and by kind** (`relay.Limiter`): tunnels'
connections, pairings begun at the page, pairing codes sent by machines,
and exchanges for a token.

- Each is `--limit.<kind>`, a count per period: `10/m` by default, and
  `60/m` for tokens, as the agents of a vendor come from few addresses.
  The count may be done at once, and one more each period divided by
  it. What is over is answered 429.
- What an agent asks at `/mcp` is not limited by address, for the same
  reason, and has a token.
- The address is the one a request came from, or the last one in the
  header `--real-ip-header` names, where a proxy is all that reaches
  the relay. An IPv6 address counts as its /64.
- One relay counts in its memory (`internal/rate`'s `Limiter`, with
  `golang.org/x/time/rate`, 100,000 keys at most). The limits and their
  defaults are `adrelay`'s, and the relay's package knows none. Several
  relays would count where all of them see, behind the same interface.

## What is to be a library

The protocol, the machine's end and the relay take: a key; endpoints,
each a name, an MCP server, whether it has a grant and what a grant may
call; and for the relay its keys, its limits and the agents it pairs
with. Asking a person, keeping a key and keeping grants are a command's,
here `ad`'s.

Still of adfile in the two packages, to be given names when they move:
the contexts of the signatures and of the id, and what the relay tells a
model of a tunnel that is away, which names `ad tunnel serve`.

## Open questions

Read on 2026-12-03 in the two vendors' documentation for those who build
connectors.

- **Which agents speak the latest revision.** Neither says. Claude's
  names the authorization specifications of 2025-03-26, 2025-06-18 and
  2025-11-25 and no later one. ChatGPT's tells a builder to confirm
  "that initialization succeeds", which is the handshake the latest
  revision removed. Whether each is content with a server that gives no
  session id and refuses a `GET` is what a trial has to show.
- **What pairing has to meet.** Both identify themselves with a Client
  ID Metadata Document when the authorization server's metadata has
  `client_id_metadata_document_supported: true` and `none` among
  `token_endpoint_auth_methods_supported`, and both need PKCE with
  S256. ChatGPT's document is `https://chatgpt.com/oauth/client.json`
  where the server names its issuer in the authorization response (RFC
  9207), and its redirect is then
  `https://chatgpt.com/connector_platform_oauth_redirect`. Claude's
  redirect is `https://claude.ai/api/mcp/auth_callback`; that its
  document is at `claude.ai` is read from Claude Code's and not yet
  seen for the chat's connectors. Claude asks again when a request is
  answered 401, which is what a token with no refresh token needs; what
  ChatGPT does then is not said. Claude waits 10 seconds for the
  metadata and the token, and 240 for a tool.
