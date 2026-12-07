# The tunnel

Status: a design, partly built. `ad mcp` is built. Of the tunnel, these
are built: the messages, the proof of the key and the passing of requests
(`internal/tunnel`, `internal/relay`), the WebSocket that carries them,
`ad tunnel serve`, which makes and keeps its key, connects and connects
again, `adrelay`, which takes tunnels at `/tunnel`, the agent's endpoint
`/mcp/<id>`, the tokens it takes, and pairing: the relay as an
authorization server, its page, the codes, `ad tunnel pair`, the grants
it keeps until `ad tunnel forget`, and `ad tunnel allow` for another
project of an agent that is paired. The limits by address are built
too, and so is the tool that applies. Pairing is proven by tests that play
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

- **`ad mcp [--projects <dirs>]`** is an MCP server on standard input and
  output, for an agent on the same machine. It needs no relay and no
  pairing.
- **`ad tunnel serve [--relay https://relay.adfile.dev] [--projects <dirs>]`** is
  the same server, reached through a relay at an address of its own,
  which it prints, as `ad tunnel url` does with nothing served: an
  agent is given that address as a connector. It
  serves the projects of the directories, or the one it runs in, until
  it is stopped, and asks nothing once it runs.
  `ad tunnel pair --code <code>` lets an agent in, `ad tunnel allow
  <host>...` lets one that is paired in to another project, and
  `ad tunnel forget <host>...` takes that back, each a command that
  ends, run beside it. `ad tunnel serve --pair-code <code>` lets an
  agent in and then serves, for where no tunnel runs yet.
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
  `ad`, beside the machine's key, and which of them may enter a project by
  the project. The relay keeps no record of grants, so a
  relay that is restarted, or replaced by another instance with the same
  signing key, loses nothing.
- **No accounts.** A tunnel is known by its key. Nobody signs up.
- **The protocol knows no adfile.** `internal/tunnel` and
  `internal/relay` are to be a library of their own some day, for any
  MCP server behind a relay: they are given a key, the names of what is
  served and a question to ask of a grant, and know neither a profile
  nor a project nor a tool. What asks a person is the command's.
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
`ad tunnel serve`, `ad tunnel pair` or `ad tunnel url` runs and kept in
`~/.config/adfile/tunnel.key`, beside the profiles and of none of them:
a file its owner alone reads, not encrypted, as an SSH key is kept. A
profile is a project's, what it reaches the platforms with, and the key
is the machine's. The public key is the tunnel's
identity. A new one would orphan every token bound to the old; no
command makes one yet. The protocol is given a key and does not ask
where it is kept: another program may have one for the machine.

**An endpoint.** One MCP server behind a key, which an agent has as one
connector: the key and a name, which is a list of words in order and
may be of none. Its id is a hash of the two, 26 letters and digits, and
its address at a relay is `/mcp/<id>`. The id says nothing of the name,
is the same at every run, and is made by the machine with no word from
a relay; a relay that is told a key and a name makes it again, and so
holds no list of them. `ad` has one endpoint of a key, named `adfile`,
and tells the projects behind it apart itself (below). Another program
may have an endpoint for each server it has.

**A grant.** One paired agent of one key: an id the CLI makes at
pairing, with the agent's client id and the name it gave then, which
is its own word and so is shown beside the id and never in place of
it. The grants of the machine's key are
kept beside it, in `tunnel.yaml`, in the clear. A project
keeps which of them may enter it, and the tools each may call beside
those every agent may (`allow`, which is `apply` or nothing today), in
its `.adfile/tunnel.yaml`. `ad tunnel forget <host>...` removes those of
the agents at the hosts from the project, and with `--all` from the
machine, which ends them everywhere.

**An access token.** A value the relay signs with its own secret, opaque to
the agent. It states the endpoint's id, the grant's id and when it
expires, and its signature covers the relay's host, so that it is good at
no other relay (the audience) and at no other endpoint. Which agent it
was given to is in the grant, which the CLI keeps. The relay checks its
signature and expiry on every request, and that it is of the endpoint
asked; the CLI checks that it still has the grant.

## Pairing

The agent side is MCP's authorization, which is OAuth 2.1 with PKCE
([spec](https://modelcontextprotocol.io/specification/2026-07-28/basic/authorization)).
The page a person is sent to for consent is where the code is shown.

1. The agent posts to the endpoint's address, `/mcp/<id>`, with no
   token. The relay answers 401 with
   `WWW-Authenticate: Bearer resource_metadata="…"`.
2. The agent's client reads the protected resource metadata, which is
   the endpoint's, and the authorization server metadata, both served
   by the relay, and opens `/authorize` in the person's browser with
   the endpoint's address as the `resource` (RFC 8707).
3. The page shows the agent's name, the host of its redirect URI, and a
   pairing code, and waits. A code is 8 characters of an alphabet without
   look-alikes, is good for one use and for 5 minutes.
4. The person runs `ad tunnel pair --code <code>`, one of the two
   commands the page names under the code, which posts the code to the
   relay with the name of its endpoint, signed by the machine's key.
5. The relay answers which agent the code belongs to, or that the agent
   asked for another endpoint than this key's: a connector of another
   machine. The CLI shows the name and the redirect host and asks yes
   or no.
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
| CLI   | `auth`  | `algorithm`, which is `ed25519`; `key`, the public key; `endpoints`, the names of what is served, each a list of words; `signature` over the algorithm, the host the CLI dialed, the nonce and the endpoints' ids |
| relay | `ready` | |

At any time the relay may end the connection with `bye` and a `reason`:
`version`, `algorithm`, `proof`, `endpoint`, `replaced`, or `codes`.

A name is of 8 words at most, each of 1 to 128 bytes, and a connection
serves 64 endpoints at most; a relay says `endpoint` of what is not so,
and of a connection that names none.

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

One connection per endpoint: a connection that serves an endpoint
another has replaces that one whole, which is told so and exits. So a
tunnel that comes back takes over from the connection it lost, which
the relay may not know is gone yet. Refusing the second in place of
the first was weighed and left (2026-12-05): it is safe only with a
probe of the first, a wait and a reason more, and who starts a second
has the key. Several connections of one key
serve at once where their endpoints are others. WebSocket pings keep
the connection open.

## The agent's connection

The relay is an MCP server over Streamable HTTP as revision 2026-07-28
has it: every request is its own POST to `/mcp/<id>`, there are no sessions,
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
| `POST /mcp/<id>` | the MCP endpoint of an endpoint |
| `GET /.well-known/oauth-protected-resource/mcp/<id>` | where the authorization server is |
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
  answers at, and a nonce; `POST /pair/answer` has the code, the nonce
  and the grant, or none.
  Each has the machine's key, the name of its endpoint, its algorithm
  and a signature of the relay's host, the path, the endpoint's id, the
  code, the grant and the nonce, under a context of
  its own. The code is said with no nonce: it is the relay's, is good
  once and for 5 minutes, and saying it again changes nothing. The
  answer is signed with the nonce the relay made for the pairing when
  its code was said (decided 2026-12-05), one for a pairing and the
  same however often the code is said: an answer kept from an earlier
  pairing is of none that comes after, should a code ever be made
  twice. A code is the key's that claimed it first and no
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
- **An agent's address is an endpoint's** (decided 2026-12-05, in place
  of one address for every machine). An agent has a connector by its
  address and one token for it, and takes no address twice: so what is
  to be reached apart has an address apart. It is `/mcp/<id>`, the id
  a hash (SHA-256, the first 16 bytes, in base32) of the key and the
  name's words, each with its length, so that no two names read as
  one. A hash and not the two written out: the address is then of one
  shape whatever is behind it, a name is seen by nobody who has the
  address, and the relay does not have to read it back, as whoever
  serves or pairs says the key and the name and the relay makes the id
  again. Not a name the relay gives out, which it would have to keep.
  A token is of the id, and is refused at another. An agent that asks
  at `/mcp` alone, as before, is answered with an error that says to
  add the address `ad tunnel serve` prints.
- **The agent says which endpoint it wants a token of** with
  `resource`, as the protocol has a client do since 2025-06-18, and the
  relay holds the machine that claims the code to it. An agent that
  says none is paired with whatever endpoint the machine names, and is
  refused at its own address where that is another: there is one
  authorization server for all endpoints, and it is not told otherwise.
  One for each endpoint would be, at the price of an issuer with a
  path, which agents find in several ways.
- **Projects are behind one endpoint, and a tool is told which**
  (decided 2026-12-05). The protocol has no servers within a server,
  and a connector for each project is a connector to add and a pairing
  for each, with the same ten tools in every one. So `ad` has one
  endpoint of a key, and every tool takes `project`, the name of a
  project, which may be left out where the agent may use
  one project alone; `list_projects` names them. The name is the one
  the project's `adfile.yaml` says (decided 2026-12-05; before, it was
  the directory's): it is committed with the project, so it is the
  same on every machine and in every clone, two directories of one
  name are two projects, and a project has a name where there is no
  directory. It is read when the command starts. Nothing is
  remembered between calls. `ad tunnel serve` and `ad mcp`
  take the directories as `--projects`, with commas between, and no
  argument: each a path or a pattern of paths (`clients/*`,
  read by `ad`, as an agent starts a command with no shell): a
  pattern's directories that are no projects are left out. Two
  projects of one name are refused. A plan's id is of one project, and so is what an agent
  may apply. Where a tunnel serves a project is not the agent's to
  know: it has the name and no path.
- **The key is the machine's, and a profile is a project's** (decided
  2026-12-05; before, the key was a setting of a profile, encrypted
  with it, and a tunnel served the projects of one profile). A profile
  is what a project reaches the platforms with, as a connection is in
  a hosted service; what a relay knows is the machine. So the key is
  in `~/.config/adfile/tunnel.key`, a machine has one address at a
  relay, and one `ad tunnel serve` or `ad mcp` serves projects of
  several profiles, each with its own credentials: `--profile`, or
  else what the project remembers, or else `default`. The key is not
  encrypted: it is a file its owner alone reads, as an SSH key is,
  since what it opens is less than what is beside it. It lets one
  stand in for the machine at a relay, where agents that hold tokens
  would send their requests, and it holds no platform's credential.
  Pairing, `url`, `allow` and `forget` so open no settings and ask
  nothing. The settings of every profile that is served are opened
  when the command starts and not at the first request of a project,
  so that a wrong passphrase is known then, and nothing is asked once
  it serves. Each passphrase is asked for, by the file's name, and
  none is tried on another's file; where more than one is asked, a
  line says that settings encrypted to an age key file ask nothing.
  With no terminal `ADFILE_PASSPHRASE` is every profile's.
  `list_projects` says each project's profile.
- **Grants are the key's, and who may enter is the project's** (decided
  2026-12-05; before, a grant was a project's alone, and a tunnel
  served one project). The grants of the key are in `tunnel.yaml`
  beside it, each an id, the agent's client id and its name, in the
  clear: a grant lets in only who has the token the relay signed for
  it and for this key's endpoint, so the file is no credential. A
  project's `.adfile/tunnel.yaml` has the grants that may enter it,
  the same way, and which of them may apply: a grant the key no longer
  has enters nothing, whatever a project says. `ad tunnel pair` makes
  a grant and lets it in to the project it is run in, and
  `ad tunnel serve --pair-code` to the projects it serves, with one
  answer for them all; `ad tunnel allow
  <host>...` lets the grants the key has of an agent in to another
  project, asks as the pairing does, and reaches no relay, so the
  agent keeps its connector and its token. A project that is moved
  keeps who may enter it. The directory has a `.gitignore` of `*`,
  written with it: a grant that was taken back must not come back with
  an old revision. No tool of the agent's reaches the directory.
  `ad tunnel forget <host>...` takes a project's back, and with
  `--all` the key's. A tunnel that runs reads the grants again where
  their file was written since, at an agent's next request, so a
  pairing, an allowing and a forgetting reach it with no restart.
- **What a grant may call is asked by the tool's name, in the tunnel**
  (decided 2026-12-05; before, a project's file listed the grants that
  may apply, and the tool checked). A server the tunnel did not write
  knows nothing of grants, so the one thing that holds for any server
  is the name of the tool that is called. An endpoint is given
  `Allows`, asked of each `tools/call` with the grant, the tool's name
  and its arguments; a call it does not allow never reaches the server
  and is answered as a tool that failed, with a text that says the
  grant does not allow the tool. The list of tools is passed as the
  server gives it: nothing is taken out of it, so an agent sees one
  list whatever it may call, and a model is told why a call was not
  made. Resources and prompts are not asked about. Where the answer is
  kept is the command's. A program that serves a server of another's
  would keep the names a grant may call, and no other. `ad` has its
  own tools, so it keeps the reverse: a tool is every agent's unless
  it is gated (`gatedTools`, which is `apply`), and a grant names the
  gated ones it may call, as `allow` in the project's file, by what
  the person answered at the pairing or to `ad tunnel allow`. A new
  tool that only reads needs no grant written again. The arguments
  are asked with the name because what a grant may call is a
  project's, which they name. `ad mcp` has no grant: `--allow-apply`
  is its whole answer.
- **What is to be a library**, and what is not. The protocol, the
  machine's end and the relay take: a key; endpoints, each a name, an
  MCP server, whether it has a grant and what a grant may call; and for
  the relay its keys,
  its limits and the agents it pairs with. Asking a person, keeping a
  key and keeping grants are a command's, here `ad`'s. Still of adfile
  in the two packages, to be given names when they move: the contexts
  of the signatures and of the id, and what the relay tells a model of
  a tunnel that is away, which names `ad tunnel serve`.
- **What an agent is answered**, at `/mcp/<id>`: 401 with where to begin
  for no good token, for one of another endpoint and for a grant the
  machine no longer has; 404 for what is no id; 400 with the
  protocol's error for another revision; 200 with an error of the relay's
  own for a tunnel that is away or late (below); 403 for a page of a browser; 413
  for a message over 2 MiB. The relay does not compare the `Mcp-Method`
  and `Mcp-Name` headers with the message, as it routes by neither.
- **The pairing page** is one embedded page with no script but the one
  that waits for the pairing to end. It loads nothing: its colours are
  the project's, written into it, and its fonts the system's.
- **A tunnel that is away is an error a model reads, and no 502.** An
  agent that is answered 502 takes the server for broken, drops its
  tools and shows nobody what the body says, and the protocol names no
  status for the error of a request. So a request is answered 200 with
  a JSON-RPC error of the relay's own (-32010, and -32011 for a tunnel
  that is connected and does not answer in time), whose message says
  what the person is to do: run `ad tunnel serve`, or add the address
  it prints where what runs is on another machine. The call of a tool is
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
