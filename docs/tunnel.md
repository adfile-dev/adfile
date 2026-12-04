# The tunnel

Status: a design, partly built. `ad mcp` is built. Of the tunnel, these
are built: the messages, the proof of the key and the passing of requests
(`internal/tunnel`, `internal/relay`), the WebSocket that carries them,
`ad tunnel serve`, which makes and keeps its key, connects and connects
again, `adrelay`, which takes tunnels at `/tunnel`, the agent's endpoint
`/mcp`, the tokens it takes, and pairing: the relay as an authorization
server, its page, the codes, `ad tunnel pair`, and the grants it keeps
until `ad tunnel forget`. The limits by address are built too. This is not: the tool that
applies. Pairing is proven by tests that play
the agent; no agent of a vendor was paired yet, as that needs a relay at
a public address. Nothing here is a released contract yet.

An agent that runs in somebody's cloud (a chat in a browser, a phone) can
reach an MCP server only at a public address. The campaigns' configuration
and the platforms' credentials are on a person's machine and stay there.
The tunnel joins the two: the person's `ad` dials out to a relay, the agent
talks to the relay, and the relay passes messages between them.

    agent ──HTTPS──▶ relay ◀──WebSocket── ad tunnel ──▶ ad platforms
           (MCP)                (this document)

## The parts

- **`ad mcp`** is an MCP server on standard input and output, for an agent
  on the same machine. It needs no relay and no pairing.
- **`ad tunnel serve [--relay https://relay.adfile.dev]`** is the same
  server, reached through a relay. It runs in the directory of the
  configuration until it is stopped, and asks nothing once it runs.
  `ad tunnel pair --code <code>` lets an agent in and `ad tunnel forget
  <host>...` takes that back, each a command that ends, run beside it.
  `ad tunnel serve --pair-code <code>` lets an agent in and then
  serves, for where no tunnel runs yet.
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
  `ad tunnel` is not running. Stopping it is the off switch.
- **The machine is the authority.** Which agents are paired is recorded by
  `ad`, in the user's settings. The relay keeps no record of grants, so a
  relay that is restarted, or replaced by another instance with the same
  signing key, loses nothing.
- **No accounts.** A tunnel is known by its key. Nobody signs up.
- **What changes an account is agreed to at the terminal, once.** At the
  pairing a person is asked, of its own, whether the agent may also
  apply, and it may not unless they type a phrase that says it may
  spend money, which no key pressed out of habit does; the answer is kept with
  the grant, and pairing again changes it. An agent that may applies
  the plan it was shown and no other, by the plan's id, as `ad apply`
  would: what the plan removes is removed for good. Each apply is not
  asked at the terminal: a person
  who works through an agent is not at it, and the agent asks them
  where they are.

## Identities

**The tunnel's key.** An Ed25519 key pair, made the first time
`ad tunnel serve` or `ad tunnel pair` runs and kept in the user's
settings with everything else there. The public key is the tunnel's
identity. A new one would orphan every token bound to the old; no
command makes one yet.

**A grant.** One paired agent of one project: an id the CLI makes at
pairing, with the agent's client id. Grants are kept in the project, in
`.adfile/tunnel.yaml`. `ad tunnel forget <host>...` removes those of
the agents at the hosts.

**An access token.** A value the relay signs with its own secret, opaque to
the agent. It states the tunnel's public key, the grant's id and when it
expires, and its signature covers the relay's host, so that it is good at
no other relay (the audience). Which agent it was given to is in the
grant, which the CLI keeps. The relay checks its signature and expiry on
every request; the CLI checks that it still has the grant.

## Pairing

The agent side is MCP's authorization, which is OAuth 2.1 with PKCE
([spec](https://modelcontextprotocol.io/specification/2026-07-28/basic/authorization)).
The page a person is sent to for consent is where the code is shown.

1. The agent posts to `/mcp` with no token. The relay answers 401 with
   `WWW-Authenticate: Bearer resource_metadata="…"`.
2. The agent's client reads the protected resource metadata and the
   authorization server metadata, both served by the relay, and opens
   `/authorize` in the person's browser.
3. The page shows the agent's name, the host of its redirect URI, and a
   pairing code, and waits. A code is 8 characters of an alphabet without
   look-alikes, is good for one use and for 5 minutes.
4. The person runs `ad tunnel pair --code <code>`, the command the page
   shows whole, which posts the code to the relay, signed by the machine's key.
5. The relay answers which agent the code belongs to. The CLI shows the
   name and the redirect host and asks yes or no.
6. On yes, the CLI makes a grant and saves it. The relay redirects the
   browser back to the agent with an authorization code, and the agent
   exchanges it for an access token bound to this tunnel and grant.

The code is never shown in the chat: the model and the transcript would
read it.

Why the code goes from the browser to the terminal, and not the other way:

- A code guessed from somebody's own `ad tunnel` pairs a stranger's agent
  with the guesser's accounts. In the other direction a guessed code would
  give the guesser's agent somebody else's accounts.
- The person whose accounts they are is the one who acts, and step 5 shows
  them what they are pairing with.

A key that sends 5 wrong codes waits five minutes. A person talked into
typing a stranger's code is stopped only by step 5, which is why it names
the agent and is not skipped.

## The tunnel's connection

`ad tunnel` opens a WebSocket to `wss://<host>/tunnel`. Each message is one
JSON object in a text frame, with a `type`.

Opening:

| From  | Message | Fields |
| ----- | ------- | ------ |
| relay | `hello` | `nonce`, `version` |
| CLI   | `auth`  | `algorithm`, which is `ed25519`; `key`, the public key; `signature` over the algorithm, the host the CLI dialed and the nonce |
| relay | `ready` | |

At any time the relay may end the connection with `bye` and a `reason`:
`version`, `algorithm`, `proof`, `replaced`, or `codes`.

The tunnel names its key's algorithm so that a key of another, as ML-DSA
when Ed25519 is no longer enough, is a new name and no new protocol. A
relay that does not take it says `algorithm`, and the CLI may then prove
a key the relay does take. Today there is one. A token has the tunnel's
key in it, 32 bytes; a larger key would be there by its hash.

The signature covers the host so that a relay somebody was pointed at
cannot pass the proof on to another relay and stand in for the tunnel
there.

Pairing is not on the connection: see "Pairing, as built" below.

Requests:

| From  | Message    | Fields |
| ----- | ---------- | ------ |
| relay | `request`  | `id`, `grant`, `message`: the agent's JSON-RPC request, as sent; `protocol`: the revision its header named, if any |
| CLI   | `notify`   | `id`, `message`: a notification about that request |
| CLI   | `response` | `id`, `message`: the JSON-RPC response, which ends the request; no `message` where the agent's was a notification |
| CLI   | `refused`  | `id`: the CLI does not have the grant, which ends the request |
| relay | `cancel`   | `id`: the agent closed its connection |

`id` is the relay's, one per request in flight; JSON-RPC ids are the
agent's and pass through untouched, so two agents may use one at a time:
the CLI answers each request with an MCP session of its own. A `request`
whose `grant` the CLI does not have is `refused`, and the relay tells the
agent to pair again.

One connection per key: a second `ad tunnel` with the same key replaces the
first, which is told so and exits. WebSocket pings keep the connection
open.

## The agent's connection

The relay is an MCP server over Streamable HTTP as revision 2026-07-28
has it: every request is its own POST to `/mcp`, there are no sessions,
and the server sends no requests of its own
([spec](https://modelcontextprotocol.io/specification/2026-07-28/basic/transports/streamable-http)).
That is what lets a relay be this simple: one POST is one `request` down
the tunnel. The earlier revisions are spoken the same way, without the
session they allow (see Decided).

- With a `response` alone, the relay answers with `application/json`. With
  a `notify` first, it answers with an event stream and ends it with the
  response.
- The agent closing the connection is a `cancel`.
- The relay validates the `Origin` header, the protocol version header and
  the token, as the transport and authorization specs require, before
  anything is passed on.

Endpoints:

| Path | What |
| ---- | ---- |
| `POST /mcp` | the MCP endpoint |
| `GET /.well-known/oauth-protected-resource` | where the authorization server is |
| `GET /.well-known/oauth-authorization-server` | its metadata |
| `GET /authorize` | the pairing page |
| `POST /token` | authorization code for access token |
| `GET /tunnel` | the WebSocket for `ad tunnel serve` |
| `POST /pair` | a machine claims a pairing code |
| `POST /pair/answer` | the machine's grant for the code's agent, or none |
| `GET /healthz` | that the relay serves, for what watches it |

Agents are identified by Client ID Metadata Documents, which is where the
name on the pairing page comes from.

## When the connection breaks

The pairing outlives the connection.

- `ad tunnel` reconnects by itself, with a growing delay, and proves its
  key again. Nothing is typed.
- The agent's token stays good. A request that arrives while the tunnel is
  away is answered with an error that says to run `ad tunnel serve`.
- A token ends when it expires, when its grant is forgotten, or when the
  tunnel's key is replaced.

## What the relay keeps

In memory only: the tunnels connected now, the pairing codes waiting to be
typed, and the authorization codes waiting to be exchanged. On disk: its
signing secret. A relay is therefore one process; running several needs
the three in-memory tables shared, which is not designed.

A public relay limits connections and requests per address and per tunnel,
and the size of a message.

## Open questions

- **Which agents speak the supported revision.** Read on 2026-12-03 in the
  two vendors' documentation for those who build connectors; neither says.
  Claude's names the authorization specifications of 2025-03-26,
  2025-06-18 and 2025-11-25 and no later one. ChatGPT's tells a builder to
  confirm "that initialization succeeds", which is the handshake the
  latest revision removed. The specification says a client of an earlier
  revision fails against a server of the latest alone and has no way
  forward, and works against one that speaks both. So a relay of the
  latest revision alone may be one neither can use, which is why it
  speaks the earlier ones too. Not tried against either agent: whether
  each is content with a server that gives no session id and refuses a
  `GET` is what a trial has to show.
- **What pairing has to meet**, from the same pages. Both identify
  themselves with a Client ID Metadata Document when the authorization
  server's metadata has `client_id_metadata_document_supported: true` and
  `none` among `token_endpoint_auth_methods_supported`, and both need PKCE
  with S256. ChatGPT's document is `https://chatgpt.com/oauth/client.json`
  where the server names its issuer in the authorization response (RFC
  9207), and its redirect is then
  `https://chatgpt.com/connector_platform_oauth_redirect`. Claude's
  redirect is `https://claude.ai/api/mcp/auth_callback`; the address of
  its document was not on the pages read. Claude asks again when a request
  is answered 401, which is what a token with no refresh token needs; what
  ChatGPT does then is not said. Claude waits 10 seconds for the metadata
  and the token, and 240 for a tool.

## Decided

- **Both eras of the protocol, and no session in either.** At first the
  relay was to speak the latest revision alone; on 2026-12-03 that was
  changed, as neither of the two agents most used says it speaks it (see
  the open questions). The relay speaks 2026-07-28 and, of the earlier
  ones, those whose transport is a POST for a request: 2025-11-25,
  2025-06-18 and 2025-03-26. An earlier revision begins with a handshake,
  `initialize`, and may keep a session; here it gets no session id, so
  each of its requests is still one POST passed on by itself, and the
  relay keeps nothing. The CLI answers the handshake, and answers what
  follows it as a server without sessions does: with the handshake taken
  as done, in the revision the request's header names. A `GET`, which an
  earlier revision may open a stream with, is answered 405, as its
  transport allows. A revision that is none of these is refused as the
  spec says, with those that are spoken. The messages of several requests
  in one POST, which only 2025-03-26 had, are refused.
- **The protocol is the official Go library's**,
  `github.com/modelcontextprotocol/go-sdk`, at both ends. The tunnel
  carries messages to it by implementing its `Transport`.
- **No refresh tokens.** An access token lasts 30 days, and then the
  person pairs again. The spec would have tokens short-lived so that a
  grant taken away stops working soon; here the CLI checks the grant on
  every request, so it stops at once.
- **The relay stays stateless.** If refresh tokens are ever added, the
  record that rotating them needs is kept by the CLI, as grants are, and
  never by the relay.
- **No Dynamic Client Registration.** Agents are identified by Client ID
  Metadata Documents only.
- **Which agents may pair is a list at the relay.** A relay fetches an
  agent's metadata document only from the hosts it allows, by default
  those of the known chats, so it is never made to ask an address a
  stranger chose. The machine's end is the person, who is shown the
  agent and asked.
- **The WebSocket is `github.com/gobwas/ws`.** The tunnel pings every 30
  seconds, and either end takes a connection that said nothing for 90 to
  be gone.
- **The relay speaks HTTP without TLS**, and what faces the network before
  it has the certificate. Its `--hostname` is the name it is reached at,
  which the tunnels' proofs are of. `ad tunnel --relay` is the relay's
  URL, `https://relay.example`, and `http://` for one without TLS, as one
  tried on the same machine: a flag named for a host would not say whether
  a port or a scheme may be written.
- **The WebSocket is one way to carry the messages**, in a package of its
  own, `internal/tunnel/ws`. Frames are read by the library's
  `wsutil.Reader`, which has the rules of them and answers pings and
  closes: a message is at most 4 MiB, a limit set on the reader and not
  for the whole program, and is read as its bytes come and not as a
  header promises. A frame is written in one write from a buffer that is
  used again.
- **The first connection must be made**, and a relay that is not there
  ends the command: the name was written wrong. Only a connection that
  was made is made again, after a second at first and no more than half a
  minute. A relay that says the key is used by another tunnel, or that the
  proof is not the key's, ends the command too.
- **A token is as simple as it can be:** the number of the relay's key,
  the fields, and an HMAC of them, in base64. Only the relay reads it, so
  it has no standard's format. The number lets a relay change its key and
  still take the tokens of the one before.
- **A relay's keys are never on its command line.** `token-keys`, the
  `id:secret` pairs a token may be signed with, is read from the
  environment (`ADRELAY_TOKEN_KEYS`) or from a systemd credential, a
  file named after the flag in `$CREDENTIALS_DIRECTORY`; a credential
  that names no flag is refused. A secret is 32 bytes or more.
  `token-signing-key`, the number of the key that signs new tokens, is
  no secret, as every token says it: it is a flag as any
  (`--token-signing-key`), and is read from the environment too
  (`ADRELAY_TOKEN_SIGNING_KEY`), so that it may be set where the keys
  are. A relay does not start without both.
- **Pairing, as built**, is two posts over HTTPS and no part of the
  tunnel's connection (decided 2026-12-03, in place of a prompt where
  the tunnel runs, whose logs it was lost among). `POST /pair` has the
  code and is answered with the agent's client id, name and the host it
  answers at; `POST /pair/answer` has the code and the grant, or none.
  Each has the machine's key, its algorithm and a signature of the
  relay's host, the path, the code and the grant, under a context of
  its own. There is no nonce: the code is the relay's, is good once and
  for 5 minutes. A code is the key's that claimed it first and no
  other's. What the relay does not take is answered with a `reason`:
  `code` (404), `codes` (429, after 5 codes of no agent from one key in
  5 minutes), `proof` (401), `algorithm` (400). A key costs nothing to
  make, so that count stops a mistake and no attacker: that is what
  the limits by address are for. The page asks the relay every second and a
  half whether it may send the person back; a command that is stopped
  at its question answers no first. What waits is in the relay's memory alone and
  short-lived: a code 5 minutes, what the agent exchanges 1 minute and
  once, 10,000 of each at most. A relay that restarts loses them and
  nothing else: tokens it gave stay good.
- **Whom a relay pairs with** is `adrelay --agents`, the hosts of
  client ids or globs of them, `claude.ai,chatgpt.com` by default. A
  machine has no such list: the person who runs `ad tunnel pair` is
  shown the agent and asked. A pattern is of a
  whole host, in any case: `chatgpt.com` is not `notchatgpt.com` nor
  `a.chatgpt.com`, and no agent has a shorter name than its host. That
  Claude's document is at `claude.ai` is read from Claude Code's and not
  yet seen for the chat's connectors. The document is fetched over https
  from a public address only, with no redirect followed, 64 KiB and 5
  seconds at most, and is not cached.
- **An agent on the person's machine is answered at any port.** Where an
  agent's document has an http address of the machine itself
  (`127.0.0.1`, `[::1]`, `localhost`), the request may name any port of
  it, as RFC 8252 (7.3) has it; everything else is letter for letter.
  Found on 2026-12-03 with Codex, whose document
  (`https://chatgpt.com/oauth/codex/client.json`) has
  `http://127.0.0.1/callback` and which listens on a port of the day.
- **Limits are by address and by kind** (`relay.Limiter`): tunnels'
  connections, pairings begun at the page, pairing codes sent by
  machines, and exchanges for a token, each `--limit.<kind>` of
  `adrelay`, written as a count per period (`10/m`, the default; `60/m`
  for tokens, as the agents of a vendor come from few addresses). The
  count may be done at once, and one more each period divided by it.
  What is over is answered 429. What an agent asks at `/mcp` is not
  limited by address, for the same reason, and has a token. The
  address is the one a request came from, or the last one in the
  header `--real-ip-header` names, where a proxy is all that reaches
  the relay; an IPv6 address counts as its /64. One relay counts in
  its memory (`internal/rate`'s `Limiter`, keyed by the kind and the
  address, with `golang.org/x/time/rate`, 100,000 keys at most; the
  limits and their defaults are `adrelay`'s, and the relay's package
  knows none); several relays would count where all of
  them see, behind the same interface, which is all that is designed
  of that.
- **Grants are a project's, and the key is the machine's** (decided
  2026-12-03). The key stays in the user's settings as `tunnel.key`, a
  secret. A project's grants are in `.adfile/tunnel.yaml` beside its
  configuration, each an id and the agent's client id, in the clear:
  a grant lets in only who has the token the relay signed for it and
  for this machine's key, so the file is no credential. `ad tunnel
  serve` in another project does not have the grant, and the agent is
  told to pair again; a project that is moved keeps its grants. The
  directory has a `.gitignore` of `*`, written with it: a grant that
  was taken back must not come back with an old revision. No tool of
  the agent's reaches the directory. One machine has one key and so
  one tunnel at a time, which serves one project; several at once is
  not designed. `ad tunnel forget <host>...` takes them back. A
  tunnel that runs reads the grants again where their file was written
  since, at an agent's next request, so a pairing and a forgetting
  both reach it with no restart.
- **What an agent is answered**, at `/mcp`: 401 with where to begin for no
  good token and for a grant the machine no longer has; 400 with the
  protocol's error for another revision; 200 with an error of the relay's
  own for a tunnel that is away or late (below); 403 for a page of a browser; 413
  for a message over 2 MiB. The relay does not compare the `Mcp-Method`
  and `Mcp-Name` headers with the message, as it routes by neither.
- **The pairing page** is one embedded page with no script but the one
  that waits for the pairing to end.
- **A tunnel that is away is an error a model reads, and no 502.** An
  agent that is answered 502 takes the server for broken, drops its
  tools and shows nobody what the body says, and the protocol names no
  status for the error of a request. So a request is answered 200 with
  a JSON-RPC error of the relay's own (-32010, and -32011 for a tunnel
  that is connected and does not answer in time), whose message says
  what the person is to do: run `ad tunnel serve`, or add the connector
  again where the machine that runs is another. The call of a tool is
  answered as a tool that failed (`isError`), with the same message,
  as that is what a model is given for certain: the one thing of the
  tools the relay knows. A notification, which has no response, is
  answered 502 or 504.
- **A tunnel that is away does not end the token.** A 401 would send
  the agent to pair again, and a tunnel is away whenever a laptop
  sleeps or the command is stopped for a minute: the pairing outlives
  the connection. The relay cannot tell that from a machine that will
  not come back.
- **The first tools**, which are `ad mcp`'s and not this protocol's: read
  the plan, read statistics, read and write configuration files under the
  tunnel's directory, and apply, which asks at the terminal.
