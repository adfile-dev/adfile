# Repository Guidelines

## What this is

`adfile.dev/adfile`: marketing as code. Ad campaigns are declared in YAML,
`ad plan` shows the difference from the live accounts, and `ad apply` makes
it. Platforms are Google Ads, Reddit Ads, OpenAI Ads and Meta Ads; the schema leaves
room for more.

The command is `ad`, built from `cmd/ad`. The module is named after the
project's domain, not its repository (`github.com/adfile-dev/adfile`): the
page at `https://adfile.dev/adfile` carries the `go-import` tag, which is
all that changes if the repository moves.

## Schema

    name: acme

    accounts:
      main-google:
        google: { customer_id: "1234567890" }

    groups:
      devs-us:
        google:
          keywords: [{ text: "ci cd tool", match: phrase }]
        reddit:
          subreddits: [golang, devops]

    ads:
      launch-msg:
        url: https://example.com/launch
        google: { type: responsive_search_ad, headlines: [...] }
        reddit: { type: post, headline: "...", creative: img/launch.png }

    campaigns:
      launch:
        geo: [US]
        groups:
          - use: devs-us
            with: { reddit: { bid: { amount: 1.80 } } }
            ads: [launch-msg]
        google: { account: main-google, type: search, budget: 100/day }
        reddit: { account: main-reddit, objective: conversions, budget: 40/day }

- Four kinds, `accounts`, `campaigns`, `groups`, `ads`, each a top-level map
  by name. An account says where a platform's campaigns live and holds no
  secret; a campaign's platform block names its `account`. An account
  may have a `max_budget` (Limits, below).
- Every object is a small shared core plus one block per platform. The
  campaign's blocks decide which platforms exist; a group or an ad used
  there without that platform's block is an error.
- The core holds only what means the same everywhere: `geo`, `languages`,
  `url`, `utm`. Budget, bidding, targeting and ad formats are platform
  fields.
- An object's key is its name here; its name on a platform is the block's
  `name`.
- Groups and ads are templates. A campaign links a group with `use`,
  overrides it with `with`, and attaches ads on the link, so one group can
  carry different ads in two campaigns. The graph expands to the tree the
  platforms hold, and an object's identity is its path,
  `campaign/platform/group/ad`.
- `with` is a partial block per platform, merged over the group's: an
  object field by field, anything else replaced whole. It is checked as the
  group it makes, merged, against the whole schema.
- Nothing is written twice. Where an object usually has one field, the
  schema names it as the object's `Short` form, and the bare value stands
  for the object: a headline is its text, `{text: ..., pin: 1}` only to pin
  it. The two spellings are one value and compare as one.

### Defaults

`defaults` holds what every campaign has unless it says otherwise: `geo`,
`languages`, `utm`. A campaign's `geo` or `languages` replaces the
defaults' whole; written empty (`geo: []`) it means the campaign has none
and takes none. A campaign that writes none where there is no default has
none too: the lists are compared as any field with a default is (What is
managed), and what the platform has more is removed. Import writes each
campaign's own and no defaults.

A key belongs in `defaults` when it is of the core, campaigns usually share
it, and a platform without such a thing can ignore it without the campaign
doing other than the file reads. A platform without the key says nothing
about an inherited value, and says "not applied" only about one a campaign
of that platform alone writes itself.

- One field for one thing. Where an object has one of a thing in
  several forms, the forms are values of one field, told apart by
  shape, and never two fields of which one is written: a campaign's
  `budget` is its own, `100/day`, or a shared one,
  `{shared: search-us}`, and there is no `shared_budget`. So both
  cannot be written, a change from one to the other is one line of the
  plan, and the field is compared whichever the account has. Two
  fields would be at odds with an absent field meaning "not managed".
- A name is written bare where a field can only name an object, as the
  field says what it names: `account: main`, `use: devs-us`,
  `images: [hero]`. An object of one key, the key saying which form it
  is, is for a value that has several forms: `{amount: 100/day}` or
  `{shared: search-us}`, with the usual form's bare value its `Short`.
  A field that gets a second form gets that shape then, and no field
  is wrapped that has one.

### What campaigns share

An object of an account that several campaigns may have at once, as a
budget or a list of negative keywords, is a kind of its own, and its
section is the kind's key, as `campaigns` is: `budgets`,
`negative_keywords`. There is no section of them all with a `type`.

    budgets:
      search-us:
        google: { account: main, name: Search US, amount: 200/day }

    campaigns:
      launch:
        google:
          budget: { shared: search-us }
          negative_keywords:
            - { text: free, match: broad }
            - { shared: competitors }

- A platform declares the sections it has (`PlatformSchema.Shared`,
  an `adfile.SharedSchema` each: the section, what one of it is called,
  and its block's schema), and the core knows none by name. A platform
  that has none declares none, and the section is an error there.
- A field names one with `TypeRef`, whose `Ref` is the section. The
  core checks that the name is there, with the platform's block, in
  the account of what names it (`validateRefs`).
- It is no object of the tree and no template: one object on the
  platform, by its name, with a block that names its `account`. In a
  plan it is its kind and its name, `~ budget search-us`, before the
  campaigns where it is made or changed and after them where it is
  removed (`diffShared`). The lock keeps its id under
  `adfile.SharedPath`, `@budget/search-us`.
- A platform reads them into `Tree.Shared` and names one by its id
  where a campaign has it. Import gives each a name
  (`Tree.NameShared`); a plan gives the ids the names the lock has
  (`Tree.MapRefs`), so one the lock lacks stays an id and differs.
- An enum without a tag may have several objects, each told from the
  others by a required field no other has (`Schema.Keyed`): `{amount}`
  and `{shared}`.
- A change names one by its name. An apply is given the ids the lock
  has (`ApplyRequest.Shared`), and one the request creates is named
  within it by the platform; its id is kept as any created object's.

### Limits

An account's `max_budget` is the most the project's campaigns there may
be given to spend: a budget as the platforms write one (`300/day`,
`adfile.Budget`), or a list with one for each period. It is of the
account because that is where the currency is, and of the project
because it counts what the files write and no more.

- What is counted is `adfile.Budgets`: of each campaign the fields its
  platform's schema says are a budget (`Field.Budget`), or where the
  campaign writes none those of its ad groups, a sum for each period,
  over every platform the account has a block of. A budget campaigns
  share is counted once, however many name it, and not at all where
  none does: the core follows the `TypeRef` to the shared object's
  own `Field.Budget`, and no platform's code counts. A campaign that
  writes no budget is not counted, as its budget is not the file's.
- It is known from the files alone, as what an apply leaves is what
  they say: no platform is asked for it, and it is the same whichever
  platforms a plan reads.
- A sum over its period's limit, and one of a period no limit is of,
  make a plan that is not applied (`plan.overLimit`): `ad plan` says so
  on stderr in place of the command that applies, and `ad apply` makes
  nothing, on any account.
- It is a field of the file as any other, and an agent may write it:
  what holds an agent to it is that the change is in the files'
  history, for a person to see.
- It is not of the whole account: what others give campaigns there, in
  the platform's UI or from another project, is read by nobody.

### Countries and languages

`iso.Country` and `iso.Language` (package `iso`): ISO 3166-1 and ISO 639-1,
each a constant by its English name (`iso.Italy`, `iso.Italian`), parsed
and formatted with a layout as a time is (`iso.ParseCountry(iso.Alpha2,
"it")`, `c.Format(iso.Alpha3)`). The configuration has two letters in any
case; an unknown code is an error where the file is read. A platform writes
each its own way and keeps its exceptions in its own package (Google has
Hebrew as `iw`). A `FieldChange` carries the configuration's two letters.
The tables are generated by `iso/gen`, a module of its own so that `iso`
needs only the standard library.

### UTM

`utm` is a map of parameters (`source`, `medium`, `campaign`, `term`,
`content`, `id`) under `defaults`, a campaign, a group or an ad, each over
the one before; an empty value removes a parameter. Nothing is implied:
with no `utm` anywhere, no parameter is added, and a platform adds none of
its own. `${platform}`, `${campaign}`, `${group}` and `${ad}` are filled at
expansion; a platform's click-time macros (`{keyword}`) pass through.

Where the parameters go is the platform's `Tag`; `Untag` is the reverse for
import: an ad whose field holds exactly what `Tag` would write gets a `utm`
and loses the field, any other is left alone.

### Schema types

A platform declares the shape of its blocks as an `adfile.Schema`, as a
Terraform provider does. The core holds a block as generic values, checks
it against the schema and renders it in the schema's order; nothing outside
the platform's package knows its fields. Unknown fields are errors.

- A field is `Required`, `Immutable`, `Computed` or `ReadOnly`. Required is
  checked where the configuration is read. Immutable: the plan says so and
  apply leaves it. Computed: the platform's to give (a location's name by
  its id), kept for a person to read, neither compared nor sent. ReadOnly:
  set in the platform's UI and not by its API; it is compared and shown,
  the core strips it from every change before a platform sees it
  (`Change.Writable`), and a change that is all read-only is not counted.
- A field may have a `Default`: what it is in an object that does not
  write it (What is managed). `ad schema` has it as `default`. A field
  with neither `Required` nor `Default` is not set where it is not
  written, and is compared all the same.
- `TypeEnum` is a sum type: its `Variants` are schemas. A string with a
  `Value` is a constant, and an enum of constants is a field with a few
  allowed words. A platform lists every word its API version has, so that
  whatever an account holds can be read.
- With a `Tag`, the variants are objects that each carry the tag as a
  constant: an ad is the kind its `type` says and has only that kind's
  fields. Without a tag, variants are told apart by shape. Variants that
  cannot be told apart make the schema wrong; `PlatformSchema.Check`, run
  by a test of every platform, says so.
- `TypeAsset` names an asset (below).
- Every field has a `Description`, a sentence from the platform's docs
  with the limits they state, or its list has one of its elements: it
  is what `ad schema` gives an agent of the field. A test of every
  platform holds it (`TestSchemaDescriptions`).

### Assets

An asset is a file ads are made with: an image. `assets` gives each a name
and a `file`, relative to `adfile.yaml`; a name that is no asset or a
missing file is an error before any platform is asked. An asset is not an
object of the tree. It is uploaded once, when something applied names it,
and is identified by `adfile.AssetRef`, the name plus a digest of the file,
so new content under an old name is a new asset. The lock keeps the id of
each reference; an asset nothing names any longer stays in the platform's
library.

Import writes an account's images under `assets` (or `--assets`). Content
an account has under several ids is one asset, and the lock keeps every id:
the first as the asset's, the rest as copies (`adfile.AssetCopyPath`).

## Files

- A project is a directory, as a repository is to git: `adfile.yaml`,
  `adfile.d/`, `assets/` and `adfile.lock`. It is one by its
  `adfile.yaml`, as a module is by its `go.mod`, and that file says its
  `name`, which is required (`checkProjectName`): what the project is
  called wherever several are told apart, as by an agent, whatever the
  directory is called. The name is written as a profile's is, and in
  no file of `adfile.d`. Only `ad init` reads a directory's name, once,
  for the name it writes. A command works in the
  current one, or in the one `-C` (`--dir`) names before the command, as
  git has it: `ad -C path plan`. It is a flag of the root, and there is
  none for a file.
- `.adfile/` in a project is what `ad` keeps of it on this machine: no
  configuration, no credential, and nothing committed, as the directory
  has a `.gitignore` of `*` written with it. Today that is `profile`,
  the name of the settings it is worked on with. It holds settings
  and nothing that says who is trusted with the project: that is the
  machine's to keep, outside the directory whoever works in it may
  write, as git takes `safe.directory` from no repository's own
  configuration. No tool of an agent's reaches it.
- The configuration is `adfile.yaml` plus every
  `*.yaml` in `adfile.d` beside it, read as one. A name lives in one file
  only; the same name in two is an error naming both. Errors name their
  file and line.
- Reading (`internal/yaml`) is strict: an unknown section, platform or
  field, a value of the wrong type and a duplicate name are errors.
- The writer puts every list element and every field on its own line, with
  an empty line between sections and objects, so a change is one line in a
  diff. What import writes, the reader reads and the writer writes again
  byte for byte; a test holds that.
- `adfile.lock`, beside `adfile.yaml`, is the only state and the only
  identity: per platform, the id of each object by its path. It holds no
  settings and no secrets, is committed with the configuration, and losing
  it means importing again. An object is never found by its name.
- The lock may hold one id under several paths, as an import over a file
  leaves it. The plan removes such an object once, and not at all while the
  configuration still has it under another path.
- The user's settings are a profile's, and each profile has its own
  credentials: `~/.config/adfile/profiles/<name>/settings.yaml`, with
  what is beside the file, as its key file, the profile's too. Which
  profile a command works with is what `--profile` names, a flag of
  the root, or else what the project remembers, or else `default`,
  which is a profile as any other. There is no flag for a path. A
  project remembers a name in its `.adfile/profile`, on this machine
  alone; `connect` and `init` write it where they are given
  `--profile`, and no other command does. A remembered profile is said
  on stderr when the settings are read, as nobody typed it.
- A profile's settings are the platforms'
  flags as YAML, encrypted whole with a passphrase (age, armored) unless
  `--plain`. Commands that need them call `config.load`, which fills the
  flags that neither the command line nor the environment set; the root
  does not, so help asks for no passphrase. In place of a passphrase the
  file may be encrypted to an age key file, as `age-keygen` writes one:
  `connect` writes to the one `--identity` (`-i`, as age has it) names, a path and so no
  secret, or to the one the file was opened with. The file itself says
  which it is, and one encrypted to a key is opened with the key file
  `--identity` names, or `key.txt` beside the settings, and nothing is
  asked. `ad` makes no key file.

## What is managed

**It is an object that is managed or is not, and the lock says which.**
An object the lock does not have is never changed or removed. One the
lock has and the configuration dropped is removed, and the plan says so
first.

An object that is managed is the configuration's whole: every field of
its schema is compared and set, and none is "the platform's until it is
written". The file is what the account has, and what was changed in the
account shows in the plan. A field is one of three:

- **Required**: every such object on the platform has it and it cannot
  be taken away, as a campaign's budget. One that lacks it is an error
  where the file is read.
- **With a default** (`Field.Default`): not set reads back as a value,
  which is what the field is where it is not written. `paused` is
  false, a list has nothing, Reddit's `platforms` are `[all]`.
- **Neither**: it can be absent on the platform, as a bid's cap or an
  end time. Not written, it is not set, and what the account has of it
  is taken away: `cpc: 0.75 → null`.

And:

- `null` is "not set" written out, the same as the field not being
  there. It has a use in a link's `with`, where it unsets what the
  group has (`merged`). Only the word counts: a key with nothing after
  it is an error.
- A platform clears what it is given as not set (`FieldChange.To` is
  nil) where its API can, and where it cannot, `Narrow` says that the
  account has one and that it is to be written. A field of which that
  is always so is to be `Required`.
- A default is what the platform's docs say the field is of an object
  that was given none, or where they say nothing, what is read back of
  one; an apply sets it either way. An object that is created is sent
  each default that is a value (`defaulted`), and the plan shows it.
- A new object with no `paused` runs, and the plan says so in the
  object it shows.
- A `name` that is not written is the object's key (`named`), which is
  what it is made with.
- Import writes nothing that is its default (`Tree.Sparse`), and the
  plan of what it wrote is no changes.
- A read-only field that is not written is not compared: one that
  cannot be set is not shown as differing from what nobody wrote.
- A campaign's `geo` and `languages` are the core's, and their default
  is none on every platform (Defaults).
- A field is left to the platform by writing `!platform` in place of
  its value, a tag with nothing after it (`adfile.Unmanaged`,
  `adfile.UnmanagedTag`): `start_time: !platform`. It is the one field
  that is not the configuration's in an object that is. It is never
  compared, never sent and never in a change: the core takes it out of
  what a platform is given (`Change.Writable`, `managed`), so a
  platform's package knows nothing of it, and an object is made
  without it, as one that was told nothing. It is written, so a
  `Required` field that is left is there. It is of a field of a block
  or of an object in one, a link's `with` too, and of nothing in a
  list, which is compared and set whole. `ad pull` and `ad fix` leave
  it as it is. Import writes it where an account has what cannot be
  written here, as an image that is served nowhere. No field is left
  unless it is written so: one that is not written is still taken
  away.

A renamed object is, to the lock, one object gone and another to make. The
plan hints at this where a created object says all that a removed one did;
only a person decides, with `ad mv`.

## Commands

**`ad connect [platform...]`** saves the platforms' credentials in the
user's settings. With no name it covers the platforms that have credentials
and those a person agrees to. It fetches what a person would otherwise
fetch by hand, such as an OAuth refresh token. It is a guide: before a
platform's first question it says, in numbered steps, where its
credentials are made; credentials the platform refuses are asked for
again in a terminal (`setUp`), with what was typed kept, and nothing is
written until every platform took its own; and it ends with the
commands that import (`cmd_connect_done.txt`).

**`ad init`** starts a project: it writes an `adfile.yaml` that has the
project's name and says nothing else yet, comments alone, and makes an
empty `adfile.d`, in the
current directory or in the one `-C` names, which it makes. The name is
the directory's, or the one `--name` gives. `.adfile` is
not its to make: that is made when there is something to keep in it. It
asks nothing, reads no settings and reaches no
platform, and where an `adfile.yaml` is there already it writes nothing
and says so; files that are in `adfile.d` already are the project's from
then. What it writes after the name is a file beside the command
(`cmd_init_adfile.yaml`). A project with nothing in it is one: the plan of
it is no changes, and an agent can be let in to it.

**`ad import <platform>`** reads an account into an `adfile.Tree`, and
`adfile.Fold` turns the tree into configuration, merging groups and ads
equal in every field. It reads into a project, which `ad init` starts,
and writes one file of its own, `adfile.d/<platform>.yaml`
or `--into`, and never one a person wrote. A name another file already has
gets the platform's name appended, and import says so. It adds to the lock;
`--overwrite` replaces that file and has the lock forget what the file had.
It reports on stderr what it saw and left out. It does not run `fix`.
`--campaign`, which may be given several times, is the campaigns to
write, each by its name on the platform or a glob of names
(`patterns.pick`): the account is read whole and the tree loses the
rest, with the assets no campaign that is left names, so no platform
knows of it. A project then has those campaigns alone of an account
that others have theirs in. One that is no campaign's is an error that
lists the names the account has.

**`ad plan`** changes nothing. Per platform it expands the configuration
(`adfile.Expand`), reads every account at once, and prints the difference
(`adfile.Diff`) in the order of platforms and accounts. No id in the lock,
or one the platform no longer has: create. A written field with another
value on the platform: change. Lists compare whole and in any order,
decimals as numbers. What is created or removed is shown in full, including
everything under a removed object. After a plan with changes it says,
on stderr, the command that applies that plan and no other:
`ad apply --plan-id <id>`, the id being of what the plan printed. A
plan of some platforms has none.

`plan` and `stats` take `--platform`, the names of the platforms to read
with commas between: no other is asked anything, so its credentials are
not needed, and nothing is said of its accounts. A name that is no
platform's is an error of usage; one the configuration has no account of
is said on stderr. `apply` has no such flag: what part of a plan is
applied is not decided yet. The agent's tools have it as `platforms`.

**`ad apply`** prints the plan, asks, and makes the changes; without a
terminal it needs `--yes`. A platform says what of a change it can make
(`Narrow`); the rest is listed as not applied, never dropped silently.
Where the platform allows, every account is checked without changing
anything before any is changed, and each account's changes are made whole
or not at all. A created object is paused where the configuration says
so (What is managed). An object taken out of the configuration is removed for good,
as far as its platform removes, and a plan that removes is confirmed by
typing the word: a removal is a removal, and to stop an object and keep
it is its `paused` field. The lock forgets it and what is under it. Ids
of created objects are written to the lock as each is made.

**`ad mv <kind> <old> <new>`** tells the lock a new name after it was
changed in the configuration. It rewrites paths and touches no platform.

**`ad pull`** writes in the configuration what the accounts have: it is
`ad apply` the other way, for what was changed in an account and is to
stay. It makes the plan, and every field the plan would set is given the
value it would be set from (`adfile.Pull`), so that the plan of what is
written sets none. It changes nothing on a platform and nothing in the
lock, takes `--platform` as `plan` does, and asks. What it shows is not
the plan, which would read as what `ad plan` prints: it is what the
files are given, by file and object, `+` a field as it is to be written
and `-` one taken out (`printPulled`).

- A field the account has not set, or has as its default, is taken out
  of the file, and a name that is the object's key is not written.
- A campaign's field, and a shared object's, is written in it. A group
  is a template, so what an ad group has otherwise is written in the
  link's `with`, in its campaign alone, and never in the group: `null`
  there where the group writes what the ad group has not set, and
  nothing where the two are the same. A `with` left with nothing is
  taken out.
- An ad has no `with`: one that a single ad group has is written in,
  and one that several have is left and said. So is an image, and what
  the plan would create or remove, which is no field.
- A file is changed as `ad fix` changes one, in the lines of the field
  (`yaml.SetField`): where the object it is in is on one line, in the
  lines of the nearest field above that has its own. What is written
  is read again, and is written only if it says what was pulled and is
  a configuration.

**`ad fix`** rewrites the configuration to say the same in fewer words. It
and `ad pull` are the commands that write a file a person wrote. It reads no platform,
and leaves the plan unchanged. A fix is a rule of the root package
(`LiftDefaults`, `LiftUTM`, `MergeSame`) that returns the fixed
configuration and what differs; `internal/yaml` changes only those lines,
so comments and layout stay. The result is read again and written only if
it equals the fixed configuration. It shows the changes and asks. In order:

1. `geo` and `languages` that every campaign writes alike move to the
   defaults, given two campaigns or more and no default yet; a campaign
   that repeats the defaults stops. They go in the file that has
   `defaults`, or else in `adfile.yaml`, after the project's name.
2. A UTM parameter every ad of a campaign shares becomes the campaign's
   (two groups or more); one every ad of a group shares becomes the group's
   (two ads or more). A template keeps what not every use would give it.
3. Ads equal in all they say become one, the first by name, and groups
   likewise. Not two ads of one group or two groups of one campaign, and
   not where a UTM value contains `${ad}` or `${group}`.
4. Step 2 again. The lock is given the surviving names, as `ad mv` would.

**`ad stats`** shows what the campaigns did over a period and changes
nothing. A platform's `Stats` returns a row per campaign, ad group or ad
with the numbers that mean the same everywhere (`adfile.Stats`):
impressions, clicks, spend in millionths of the account's currency, and
conversions by the platform's own count. Rates and costs per click,
thousand impressions and conversion are computed by the command. Rows are
named by the lock; an object the lock has and the platform did not report
gets an empty row. A campaign the lock lacks has no row, nor has
anything under it, as an account may hold the campaigns of several
projects; an ad group or an ad the lock lacks in a campaign it has is
shown under the platform's name as not managed. Costs are not summed
across accounts. A platform's
extra metric is not a column until every platform has it.

The period is `--since` up to `--until`: a time ago (`2d`), a day, a day
and time, `now`, `today` or `yesterday`, in local time or `--utc`, as
`journalctl` reads them. Both are taken to the hour in UTC. A platform
whose reports are coarser widens the period and says so
(`StatsResult.Since`), and the command prints it.

**`ad accounts`** lists the accounts the credentials reach and changes
nothing: every platform that has credentials is asked at once
(`Platform.Accounts`), and a row is an account, with its name in the
configuration where the configuration has it (`adfile.Same` of the two
blocks). It needs no configuration. A platform with no credentials is
said on stderr to be not connected and is no failure; one that fails is
said there, the others are listed, and the exit code is 1. It takes
`--platform` as `plan` does.

**`ad schema`** prints the JSON Schema of a configuration file, of the
2020-12 draft, and nothing else: no other format of it. It reads no
file and no settings and reaches no platform, and takes `--platform` as
`plan` does.

- The schema is `yaml.JSONSchema`, beside the reader it describes: the
  core is written there by hand, and each platform's blocks are made of
  the schema it declares (`convert`), under `$defs` as
  `google.campaign`. Its types are `github.com/google/jsonschema-go`'s,
  which the protocol's library already has in the build.
- What JSON Schema has a word for is said with it: a tagged enum is
  `oneOf` with the tag a `const`, a `Short` object `anyOf` the bare
  value and the object, `ReadOnly` and `Computed` are `readOnly`. What
  it has none for is a keyword of ours: `x-immutable`, `x-computed`,
  `x-asset`.
- `--path` is the schema of one value (`yaml.JSONSchemaAt`), by its
  path as an error of `Decode` writes one, with any name and any index:
  `campaigns.x.google.keywords[].match`. It is a schema of its own,
  with the `$defs` it refers to, and what several types of an object
  have each their own way is `anyOf` them. A path to nothing is an
  error of usage that lists the fields there are.
- `--compact` has jq's letter, `-c`, here and wherever JSON is printed.
- It takes what `Decode` takes and no other, which `TestDecode` holds
  of each of its cases. It is stricter in three things: a text written
  as a number, which it wants quoted, `null`, which it takes only
  in a `with`, where it means something, and `!platform`, a tag of
  YAML's that JSON Schema has no word for, which its description
  says.

**`ad mcp`** serves an agent on this machine over the Model Context
Protocol, on standard input and output, or over HTTP with `--listen`.

- The protocol is the official library's,
  `github.com/modelcontextprotocol/go-sdk`, and no code of ours: which
  revisions are spoken is the library's to say, and whatever else is to
  carry the messages is one of its transports or implements its
  `Transport`.
- The tools are in `cmd/ad` (`served.server` registers them); their
  arguments are structs whose `jsonschema` tags are what a model is
  told. They are the same on every machine, and each has a title and
  every hint of its annotations.
- It serves the project of the current directory, or those `--projects`
  names: paths or patterns of paths with commas between, which `ad`
  reads itself (`config.servedFiles`), as an agent starts a command
  with no shell.
- A project is named to an agent by the name its `adfile.yaml` had when
  the command started (`projectName`), and by no path, so two of one
  name are refused. Every tool takes it as `project` (`route`), which
  may be left out where the agent may use one project alone. Nothing
  is remembered between calls.
- A profile is a project's (`config.profileOf`), so one command serves
  projects of several. The settings of every profile are opened before
  anything is served (`newServed`), each passphrase asked for and none
  tried on another's file. A profile's settings are read again at the
  call after their file was written (`settings.refresh`), as
  `ad connect` writes it, with the passphrase they were opened with
  and nobody asked: a file that does not open so is said in the log,
  and the settings stay as they were.
- `plan`, `stats` and `list_accounts` run the command a person has,
  with its flags and no terminal, and return what it printed.
  `list_projects` says of each project its name, its profile, the
  accounts the configuration names, and whether the agent may apply
  there. `schema` runs `ad schema` and is of no project, so it takes
  none and is every agent's.
- `pull` runs `ad pull --yes`, and alone, as it writes files: an agent
  that may write a file may be given what the accounts have, and what
  was written is the result. With `dry_run` it is `ad pull --dry-run`,
  which shows that and writes nothing; it writes by default, as what
  it writes is files, which a revision takes back. With `commit` it
  saves the project's files as a revision afterwards, as `apply` does
  and with what `apply` asks first, so that where it cannot, nothing
  is written: the message is what was written. It is of the files
  whole, with what else they have that no revision has, and none is
  saved where the pull wrote nothing. It is every agent's, as the
  files are.
- `list_files`, `read_file`, `write_file` and `edit_file` reach the
  configuration file, the YAML files of its drop-in directory and the
  lock, which is not written. `write_file` replaces a file whole;
  `edit_file` replaces pieces of one, each a text that is in the file
  once, makes all of its edits or none (`findOnce`), and says the lines
  it changed.
- `list_assets` says what images there are, as an agent can open none:
  each file the configuration names under `assets` and each file in
  the project's `assets` directory, named or not, with its name there,
  its format, its size in pixels and in bytes (`assetRow`). What an
  image is comes from the head of its file (`readImageInfo`). A file
  the configuration names outside the project is listed and not looked
  in. Where the configuration does not read, the files are listed with
  no names and the error is said. No tool returns an image or adds
  one.
- Tools that only read run together; one that writes a file runs alone.
- The past is the domain's `History`, which says nothing of git: an id
  is opaque, and only the project's files are named. `list_revisions`
  lists the revisions that changed those files and `read_file` takes
  one's id; where none are kept the first says so and the second
  fails. Git is the one way of it, `internal/git`, with
  `github.com/go-git/go-git`, so that no `git` need be on the machine.

One tool changes an account, `apply`:

- It is for an agent a person allowed to and no other: with
  `ad mcp --allow-apply` on this machine, or at the pairing, where it
  is asked of its own and takes a phrase to type that says what it may
  cost (`applyPhrase`), kept with the grant. It is a tool everywhere,
  and says so where it is not allowed.
- Through a tunnel it is the tunnel that answers so: a grant is asked
  of every call by the tool's name (`tunnel.Endpoint.Allows`), a call
  it does not allow never reaches the server, and the list of tools is
  not changed. A tool is every agent's unless it is in `gatedTools`,
  which a grant names in `allow`.
- It makes the plan whose id it is given and no other: `plan`, called
  with no arguments, says the id after the plan (`planID`, of what the
  plan prints), and a plan that reads otherwise by then is not applied.
  That is `ad apply --plan-id`, which a person has too. It makes what
  `ad apply` would, what the plan removes too, and runs alone.
- With `commit` it saves the project's files, with the assets they
  name, as a revision afterwards (`History.Save`): one commit on the
  branch that is checked out, by the name git has, with the plan for
  its message; nothing is pushed, no hook is run and it is not signed.
  The name is the one `git commit` would use there: the environment's
  (`GIT_AUTHOR_NAME` and the like), or the configuration's, with the
  files it includes (`include`, and `includeIf` by `gitdir` and
  `onbranch`), which the library does not read and `internal/git`
  does.
  Whether a revision can be saved is asked first (`History.CanSave`),
  so that where it cannot, nothing is applied. `ad apply` commits
  nothing.

Who starts it, and what it says:

- Nobody is asked anything where standard input is not a terminal: it
  is the agent's, so an encrypted settings file needs
  `ADFILE_PASSPHRASE`. A person who runs it by hand is asked.
- With `--listen` (`-l`) a person starts it, is asked for the
  passphrase once, and agents on this machine reach it over HTTP at the
  address, under `/mcp`, until it is stopped. Only a loopback address
  is listened on. A request is answered when it has the token
  (`Authorization: Bearer`), names this machine in `Host`, which the
  library checks, and is not a browser page's
  (`http.CrossOriginProtection`).
- The token is `ADFILE_MCP_TOKEN`, a secret as any, or one made for the
  run and printed, the one secret that is: it is made to be handed to
  an agent and is nothing once the command stops.
- It logs on standard error, with `log/slog` and
  `github.com/lmittmann/tint` for its handler, in colour only on a
  terminal that wants it: a line for each message of the protocol, and
  with `--listen` one for each HTTP request at the debug level.
  `--log-level` is the lowest level printed: `debug`, `info`, which is
  the default, `warn`, `error`, or `off`.
- Of a tool's arguments, those listed in `logged` are logged as they
  came, and any other by its size alone. Results and headers are in no
  line of the log: they are the configuration, and one header is the
  token.
- At the debug level, which a person asks for, what a call did is
  shown under its line, each line after a bar (`served.logDetail`):
  how the file that `write_file` or `edit_file` wrote differs, as
  `internal/diff` writes it in the unified format, and the plan that
  `plan` or `apply` answered with. It is the configuration, and is
  shown at no other level.
- A project whose revisions cannot be saved is said in a warning when
  the command starts (`History.CanSave`), and is asked again at each
  apply: what is in the way may be put right while the command runs.

**`ad tunnel serve`** serves the same tools to agents elsewhere, through a
relay it dials (`--relay`, a URL), until it is stopped, and takes
`--projects` as `ad mcp` does. It asks nothing once it serves. The
design, with the reason of each decision and what is built, is
`docs/tunnel.md`; what the code keeps to is this:

- **The packages.** The protocol is ours and is in `internal/tunnel`,
  with the machine's end; the relay's end is `internal/relay`. The two
  know no profile, project or tool, as they are to be a library of
  their own: they are given a key, endpoints and what answers whether
  a grant is had and what it may call. Asking a person and keeping a
  key and grants are `cmd/ad`'s. The relay is a command of its own,
  `adrelay` (`cmd/adrelay`), that anyone may run and that knows nothing
  of the tools.
- **What carries the messages** is a package under the protocol's, one
  for each way: `internal/tunnel/ws` is the WebSocket, with
  `github.com/gobwas/ws`. The rules of frames are the library's
  (`wsutil.Reader`, with the limit of a message set on it and no
  setting of the package's), and a frame is written here, in one write.
- **An endpoint** is what a relay passes on to: one MCP server behind a
  key, named by a list of words, whose id is a hash of the two
  (`tunnel.EndpointID`). A relay keeps no list of them. An agent
  reaches every one at the relay's one address, `/mcp`
  (`relay.MCPPath`), which is what `ad` prints and a guide writes: its
  token is of the endpoint of the machine its pairing code was typed
  at, and reaches no other. The relay has an address of an endpoint's
  own too, `/mcp/<id>` (`relay.EndpointPath`), where a token of
  another is refused, for what is to be reached apart; `ad` gives
  nobody that one. `ad` has one endpoint of a key, named `adfile`
  (`tunnelEndpoint`), so an agent has one connector for a machine and
  the projects are told apart by the tools.
- **The key** is the machine's and no profile's: Ed25519, made the
  first time and kept in `~/.config/adfile/tunnel.key` (`machineDir`,
  `config.tunnelKey`), a file its owner alone reads and not encrypted,
  as an SSH key is kept. So no settings are opened to pair, to allow
  or to forget.
- **Pairing** lets an agent in: the relay, which is the agent's OAuth
  authorization server, shows a code on its page, and a person runs
  `ad tunnel pair --code <code>` and says yes to the agent it names.
  That is two posts over HTTPS (`tunnel.Pairer`), each signed by the
  machine's key, and no part of the tunnel's connection, so one need
  not run. `ad tunnel serve --pair-code <code>` is the two in one
  command: the person is asked first, the relay is dialed, and the
  relay is told their answer once it passes requests here
  (`pairing.answer`).
- **Grants** are the key's, kept beside it in `tunnel.yaml`, in the
  clear, as they are no credential. Which of them may enter a project,
  and which gated tools each may call there (`allow: [apply]`), is in
  the same file, under `projects`, by the project's directory, with
  its name, and in no file of the project's (`openGrants`). A project
  that was moved, or named anew, has none, and so has another that is
  where one was: it is allowed again, and nothing follows a directory.
  What the file has of a directory that is gone is left, as it lets
  nobody in. `ad tunnel serve` says which of the projects it serves
  lets nobody in while agents are paired. `ad tunnel pair` lets the
  agent in to the project it is run in, `ad tunnel serve --pair-code`
  to those it serves, and `ad tunnel allow <host>...` lets agents that
  are paired in to another project, asking what a pairing asks and
  reaching no relay. An agent that has several grants, as one whose
  connector was added again, is asked of once, by its client id, and
  the answer is of them all. `ad tunnel forget <host>...` takes a project's
  back, and with `--all` the pairing, with what every project kept of
  it, in a project or in none. A project keeps of a grant its id and
  what it may call there, and no more: whose it is the machine's
  grant says, and what a project has of one the machine forgot is no
  grant, and goes when the file is next written (`grants.save`).
- **Who is answered.** A grant the machine no longer has enters
  nothing, whatever a project keeps. An agent is answered for the
  projects it was let in to and is told of no other. A tunnel that
  runs reads the file of grants again when it was written.
- **A relay's `--agents`** is which agents it pairs with: the hosts of
  their client ids or globs of them, each of a whole host
  (`chatgpt.com`), with no shorter name for any.

## Platforms

API facts are read from the platform's docs at the time, never from memory.
Each package has its API version as one constant.

### Google Ads

REST, as Google ships no Go client.

Spec: `https://googleads.googleapis.com/$discovery/rest?version=v26`
Docs: `https://developers.google.com/google-ads/api/rest/design/overview`
Reference: `https://developers.google.com/google-ads/api/reference/rpc/v26/overview`
Fields: `https://developers.google.com/google-ads/api/fields/v26/overview`
Release notes: `https://developers.google.com/google-ads/api/docs/release-notes`

- Apply sets fields of existing campaigns, ad groups and ads, with their
  keywords, locations, languages, sitelinks, callouts and snippets, and
  creates search campaigns, ad groups and responsive search ads.
- A campaign's budget and bidding are `Required`. A campaign to create
  needs networks, a country and an answer on EU political advertising
  besides, which an imported campaign may lack: `Narrow` checks them,
  and nothing under a campaign that is not created is created.
- A field that is not set is cleared by naming it in the update's mask
  with no value (`update.clear`), the answer on EU political
  advertising too: whether one that was given can be taken back is
  Google's to say.
- `Tag` puts UTM parameters in the ad's `url_suffix`, unless the
  configuration wrote that field.
- Images of a campaign or an ad group are read-only: the API cannot link
  them.
- A budget made to be shared (`explicitly_shared`) is one of `budgets`,
  and a shared set of type `NEGATIVE_KEYWORDS` one of
  `negative_keywords`, with its criteria as its `keywords`; a
  campaign's link to a set is `{shared: ...}` among its own negative
  keywords. Shared sets of another type are not read.
- Apply makes, changes and removes the two, in the request the
  campaigns are in: a budget's name and amount, a list's name, and its
  keywords one by one, as a shared criterion is added or removed and
  never changed. A campaign is given a shared budget by its
  `campaign_budget`, and is put on a list or taken off by a campaign
  shared set. A shared budget never becomes one campaign's, so a
  campaign that leaves one is given a new budget of its own; the
  budget of its own that a campaign leaves is left in the account.
- Stats: reports are by days of the account's time zone and hours of a day.
  Whole days are asked as days, the first and last by the hour. Ads have no
  hours, so an ad's period is the whole days it touches.

### Reddit Ads

Spec: `https://ads-api.reddit.com/api/v3/openapi.json`

- An ad shows a post, a separate object. The configuration has one ad whose
  block holds the post's fields; the lock keeps the ad's id. An ad is the
  kind of post its `type` says. The post's fields are not changed on an
  existing ad.
- Targeting is the ad group's. Countries and languages every ad group of a
  campaign shares are the campaign's `geo` and `languages`; an ad group
  keeps its own only where they differ or a place is not a country. The API
  sets targeting whole, so it is read first and sent back changed.
- A campaign that is removed is archived; an ad or an ad group is
  deleted. Reddit deletes neither what runs ("Cannot delete an ad that
  is running") nor, of ads, what was changed in the last three hours.
  So what it refuses to delete is paused where it is not paused yet,
  once, and asked for again. Where that is refused too, the error says
  it is paused, the lock keeps it, and the same apply removes it later.
- The API cannot validate without doing, and has no atomic request. A check
  is answered locally; apply makes one change at a time in the plan's order
  and stops at the first failure, whose error says how many were made. The
  lock keeps each id as it is made, and the next plan shows the rest.
- Creating an ad creates its post first (Structured Posts API), as the
  profile the account's block names or the only one the account has.
- Reddit fetches images from an address and takes no upload, so an asset
  has an optional `url`. A post that shows an image is a copy of the asset,
  and the lock keeps its id as one.
- UTM parameters live in `url_parameters` or in the ad's URL; import reads
  both, apply writes them in the URL. A text post has no click URL: a text
  ad with a `url` is listed and not made, and `Tag` leaves it alone.
- A campaign's objective is `Required`, and an ad group to create needs
  a bid. `platforms` and `view_modes` are `[all]` and `placements` both
  places where they are not written: the spec states no default, and
  that is what is read back. A field that is not set is sent as null,
  which the spec takes for a budget, a cap, a bid and the times; a
  pixel is sent so too, and what Reddit says of it is the answer. An ad
  group's own `geolocations` and `languages` are its campaign's where
  it has none. Where a campaign's ad groups differ in them the account
  has none as the campaign's, so a campaign that writes any is changed
  in the same plan, before its ad groups, and gives them to every one:
  an ad group that no longer writes its own has nothing left to set,
  and is given none where its campaign has none. An ad
  group with no `start_time` starts when it is made. A conversion pixel is
  sent only where an ad group has one, though the reference calls it
  required.
- `connect`: Reddit redirects only to the registered URL, so the command
  listens there when it is on this machine and otherwise asks for the
  address the browser ended at.
- Stats: a report by ad group was seen to have no row of an ad group
  that was deleted, though the campaign's row counts what it did; the
  docs say nothing of it. The rows are what the report has and no
  more, as on every platform: those of a campaign's ad groups or ads
  may add up to less than the campaign's own, which is the whole.

### OpenAI Ads

Spec: `https://developers.openai.com/ads/openapi.json`
Docs: `https://developers.openai.com/ads/llms-full.txt`

- One API key, a secret, of one ad account. Every request first checks that
  the key is of the account the configuration names.
- A campaign has the budget, the objective, the countries and placements;
  an ad group how it bids and conversation hints; an ad a card: title,
  text, image and URL.
- A country is two letters or a catalog place by id; both are `geo`.
  Countries are sent by their letters. No language targeting: a campaign's
  `languages` are reported as not applied on each plan.
- No place for URL parameters: `Tag` keeps them in `url_parameters`, apply
  writes them into the URL, import reads them out.
- Images are uploaded as files when an applied ad names one the API does
  not have; the lock keeps the file's id.
- Targeting, bidding and an ad's card are each set whole, so each is read
  first. Apply makes one change at a time and checks only the account.
- A campaign, an ad group and an ad are each made with an
  `Idempotency-Key`: the docs call it required of an ad group that
  maximizes results, and the API makes none without it. The key is a
  digest of the object's path and of the request (`idempotencyKey`),
  so that making the same object again, as after an answer that was
  lost, gives the one that was made. The docs do not say how long a
  key is kept: an object that was removed and is written again as it
  was may be answered with the one that is archived, which is not
  known until the API is seen to do it.
- An ad's `image` is `Required`: the spec does not call a card's
  `file_id` required, and the API makes no card without it. An ad
  whose image the API serves nowhere is imported with `image:
  !platform`, and one that is to be made with none, as one that leaves
  it to the platform, is not made (`Narrow`).
- A campaign's budget and an ad group's bid are `Required`, as the spec
  has them of one that is made. A bid to a target is read apart, as
  `target_strategy` and `target_micros`, and sent as the `strategy`
  with `target_micros`; here it is a `strategy` as any, with the
  target its `amount` (`adGroup.bid`). OpenAI deprecates the fixed bid
  of a click on January 1, 2027, and until then may make a target of
  one it is given. A description and the times that are
  not set are sent as null, which the spec takes.
- Removal archives, which cannot be undone, and an archived object
  reads as absent.
- Product-feed campaigns and multi-image ads are reported as not imported.
- Stats are by whole days of the account's time zone.

### Meta Ads

The Marketing API, of the Graph API. It has no specification to read:
the facts are its reference's pages.

Reference: `https://developers.facebook.com/docs/marketing-api/reference`
Index: `https://developers.facebook.com/documentation/ads-commerce/llms.txt`

- One access token, a secret: a system user's, with `ads_management`.
  It is sent as the `access_token` parameter, which is the one way the
  reference shows, so an error of a request is said without its URL.
  A change is a form, in which a list or an object is JSON.
- A group is an ad set. An ad is its ad and the creative it shows: the
  block holds the creative's fields, the lock keeps the ad's id. An ad
  is the part of `object_story_spec` its `type` says, and `link_data`
  is the one there is: a link with one image. An ad that shows a
  video, several links, a catalog or a post that is there already is
  reported as not imported.
- A creative is never changed. An ad that is to show something else is
  given a new one, made of the one it has, by its `creative`; the old
  one stays in the account. The reference does not say that an ad's
  creative can be set, and Meta's answer is what holds.
- The budget is the campaign's or each ad set's, and `bid_strategy` is
  of whichever has it. Amounts are in the least unit of the account's
  currency, a hundredth or, of the currencies the reference lists, one
  (`offset`).
- Targeting is the ad set's, and is set whole, so it is read first and
  sent back changed: what the block has no field of, as
  `flexible_spec`, is kept, and import says so. Countries every ad set
  of a campaign shares are the campaign's `geo`; an ad set keeps its
  own `countries` only where they differ, as on Reddit.
- Languages are locales by their numbers, the ad set's `locales`: a
  campaign's `languages` are reported as not applied.
- `age_min` is 18 and `age_max` 65 where they are not written: the
  first is the reference's default, the second its most, which is
  what an ad set given none is taken to have.
- What the reference does not say how to take away is not taken away:
  a budget, a bid strategy or amount, a destination, a start, and
  Advantage+ audience (`kept`). A spend cap is, by the number the
  reference gives for none, and an end by zero.
- Images are uploaded as bytes when an applied ad names one the
  account does not have, and are known by their hash, which the lock
  keeps.
- Removal is `DELETE`. What is archived or deleted is not read.
- The API can check some requests without doing them
  (`execution_options`), which is not used yet: a check is of the
  account alone, and apply makes one change at a time.
- Accounts are the token's `me/adaccounts`, whose page of the
  reference does not load: the edge is taken as it is known.
- Stats are by whole days of the account's time zone, and count no
  conversions: the API has what people did as `actions` of many
  kinds, and says of none that it is the conversion.
- Not read yet: an ad set's `promoted_object` and `attribution_spec`.

### Endpoints

Each platform has `endpoint` flags (`--google.endpoint`,
`--google.token-endpoint`, `--google.auth-endpoint`, and the others') that
point `ad` at a server standing in for the platform. They default to the
platform's own, are not secrets, and are saved in the settings only when
set.

## Command line

When this file is silent, do what git does; for compatibility, what curl
does.

- A platform's package defines its connection flags
  (`google.DefinePlatformFlags`); the root registers them under the
  platform's name before any command's flags are parsed:
  `--google.client-id`.
- A secret flag is listed in `isSecret` and read only from the environment
  (`ADFILE_GOOGLE_CLIENT_SECRET`) or the encrypted settings, never the
  command line. Every other flag is read from the command line and not the
  environment. A secret is never echoed, printed or logged.
- A prompt shows the current value and keeps it on Enter, checks its input
  before saving, and says what was written and where. Nothing prompts
  without a terminal: there an error names the flag or variable to set.
- Every question is asked through `internal/ui`, and no command reads
  the terminal itself: `Line`, `Secret`, `Confirm` and `Select`, each
  with a request that says what Enter means. A yes that cannot be undone
  is `ConfirmRequest.Phrase`, a word to type.
- stdout carries data. The destination changes colour and nothing else:
  the same bytes go to a terminal, a pipe and a file, less the escape
  sequences. Colours are palette slots, never fixed 256-colour values.
- Rows go through `internal/format`: `--output` (`-o`) `table`, `text`,
  `json` or `csv`, `--columns`, `--template`. A row is one struct whose
  `json` tags name its columns in every format. `json` fields are added,
  never renamed or removed. `--human` is never the default.
- The plan is the configuration's own notation, not a message: names and
  values are written as the file writes them. `+` adds, `-` removes, `~`
  changes; what goes away is grey, including the old side of `old → new`.
- The root sets the exit code and prints the error; a command returns it.
  A usage error is `cli.Exitf(2, ...)` and names the flag to pass, with its
  dashes and no placeholder: `pass --yes`.
- In a message, a name from a person or a platform (an account, a campaign,
  a country code) is `%q`, so an empty one still reads; a file path is
  `%s`.
- A command's `Summary()` is a line in a list: a capital, an imperative
  verb, no period.
- What a command says at length is a text file beside it, embedded
  (`commandTexts`), and not a string in the code: `cmd_<name>.txt` is
  its `Description()`, printed as it is written, so it is wrapped by
  hand at 72 columns; `cmd_<name>_<what>.txt` is a `text/template` of
  something it tells a person, written with `render`, whose `bold`,
  `grey`, `green`, `yellow` and `red` colour a text where the
  destination shows colour. A test holds that every command has a
  description and every description a command.
- What a person is to run next is written whole on a line of its own,
  to be copied: with `-C` and the project, and with the flags that
  were given and are needed again.

## Layout

Ben Johnson's [Standard Package
Layout](https://medium.com/@benbjohnson/standard-package-layout-7cdbc8391fc1),
in the shape the Go project gives a command at
<https://go.dev/doc/modules/layout>: commands in `cmd/`, everything
else in `internal/`.

- The root package `adfile` is the domain: the types, as the
  configuration, the schema and the tree, and the interfaces the rest
  implements, as `Platform`. Standard library only, as is `iso`.
- An interface is the domain's, or else is defined where it is used. No
  package is made to hold one.
- A package under `internal/` is named after the dependency it wraps,
  a platform (`google`, `reddit`, `openai`) or a system (`git`, `age`),
  or after the one thing it does (`yaml`, `format`, `human`, `term`,
  `ui`, `color`, `diff`, `flagvars`, `rate`, `tunnel`, `relay`), and
  holds all of it.
- The tree is by dependency and never by interface, because a system
  plays whatever roles it is given, and may be given another tomorrow.
  A package's address does not change with its roles, so a system does
  not nest below the interface it implements, even where it is nothing
  but that interface's today: git is `internal/git`, and no
  `history/git`.
- A package nests below another only where it is a way of the parent's
  one thing and can be nothing else, as `hash/crc32` is to `hash` and
  `image/png` to `image`: it implements the parent's interface, the
  parent does not import it, and who uses the parent picks it. Those
  are the formats of `format` and the carriers of `tunnel`
  (`tunnel/ws`), and what they share among themselves is an `internal`
  of the parent's. A generator is below what it generates for, a
  module of its own (`iso/gen`).
- No `util`, `common` or `tools`. What two packages share belongs to the
  domain or to the package it is about, or is written twice.
- `cmd/ad` wires the packages with `github.com/gobwas/cli` and
  `github.com/gobwas/flagutil`, and owns nothing else. One `cmd_<name>.go`
  per command. `cmd/adrelay` is the relay, one command, with the same
  rule for its flags: a secret (`token-keys`) from
  the environment (`ADRELAY_TOKEN_KEYS`) or a systemd credential named after the
  flag, never the command line. `token-signing-key`, the number of the
  key that signs, is no secret and is the one flag read from the
  command line and the environment both. Its log is a service's: `log/slog`'s JSON
  handler on standard error, and no colour. What may be asked from one
  address is `relay.Limiter`, an interface so that several relays may
  count in one place some day: the relay asks whether a kind of thing
  is allowed for an address (`relay.Limited`) and knows no limit. The
  command gives it `internal/rate`'s `Limiter`, which counts in memory
  for any key, with `golang.org/x/time/rate`; the limits and their
  defaults are the command's, flags written as a count per period
  (`--limit.pair 10/m`, read by `rate.ParseLimit`).
- No global state, no logging library, no dependency that does not earn
  its place.
- A package under `internal/` takes no logger. What it does that
  somebody may want to see is a hook of its `Trace`, a struct of
  optional `On*` function fields in `<name>_trace.go`, marked
  `//gtrace:gen`: a hook is called when a thing starts and returns the
  func to call when it is done, with what came of it. The package
  calls a hook through what `github.com/gobwas/gtrace` generates beside
  it, `<name>_trace_gtrace.go` (`make generate`), which is committed
  and never edited; the generator is a tool of the Makefile's and no
  dependency of the module. `LoggerTrace` in the same file is the
  trace that logs each hook with `log/slog`, and a command gives it
  its logger: `internal/git` and `internal/relay` have one. A hook is
  given nothing that may not be logged.

## Coding style

Standard Go, `gofmt`, short lowercase file names.

- In doubt about a name or a shape, look for precedent: the standard
  library first (grep `GOROOT/src`, not memory), then the Uber and Google
  style guides. Report what was found, silence included.
- Every exported symbol has a doc comment: a complete sentence starting
  with its name, in the current syntax (https://go.dev/doc/comment), with
  `[Name]` linking the first mention. One package comment per package.
- Comments say what a thing is or does in one line, and a why only when the
  code cannot. A field has a comment only when it says more than the name
  and the type.
- An optional field says so in its first sentence. A field's zero value is
  the last line of its comment, its own paragraph: "Zero means the
  platform's default." Always "zero", never "nil" or "empty".
- In a struct, a commented field has a blank line before it; uncommented
  fields sit together. Settings before runtime state.
- Struct literals one field per line, even for one.
- Assign a multi-line call on its own line, then `if err != nil`. An `if`
  header is one line: a condition that would wrap goes into a variable.
- `fmt.Errorf`, `cli.Exitf`, `t.Errorf` and a flag's help have one shape:
  the format on its own line, the arguments on the next. A call that fits
  in 80 columns stays on one line; a long string is split with `+`.

      return fmt.Errorf(
      	"read %s: %w",
      	name, err,
      )

      fs.BoolVar(&c.yes,
      	"yes", false,
      	"apply without being asked",
      )

- A method takes, by default, one `<Method>Request` struct after the
  context. Never a bare bool or a row of strings.
- An exported-style method name locks for itself; a lowercase one is a
  lock-held helper.
- Use the platform's words for its things; never coin one.
- Validate locally only what the platform cannot see. Its answer is
  authoritative, and a copied rule drifts.
- File modes as the standard library writes them: `0600`, not `0o600`.

## Testing

- Table-driven with `testing`; test names are lowercase phrases without
  underscores. A case is written one field per line with a `name` and holds
  data only; fakes are built in the `t.Run` body.
- Commands are tested end to end in process: arguments, environment and
  stdin in; stdout, stderr and the files written out, compared exactly,
  against a fake of the platform built from `testdata`. No test talks to a
  real account.
- A command says a path as the system writes one, as `go` and `gofmt`
  do, so on Windows with its separator. An expected path is made with
  `filepath.Join` and never written with a slash, and what a command
  said is not rewritten to compare it. What an agent is given of a
  file is its name, which has forward slashes everywhere.
- Actual first, then expected: `t.Errorf("status: %d; want %d", act, exp)`.
  The names are `act` and `exp`, never `got`. A specific error is compared
  with `errors.Is` against an `expErr` field.
- Structs compare with `go-cmp`: `opts` built once, `cmp.Equal` in the
  `if`, `cmp.Diff` only in the message, which is the thing's name and `%s`.

      if !cmp.Equal(exp, act, opts) {
      	t.Errorf(
      		"tree: %s",
      		cmp.Diff(exp, act, opts),
      	)
      }

- Stubs are structs of `Do*` function fields, with a compile-time interface
  check and a default error naming the method.
- No helper that wraps one call and fails on its error. A helper earns its
  place by combining checks, building a fixture or registering cleanup.
- `Test*` functions come first in a file; fakes and helpers below.
- Expected values come from the platform's docs, not from what the code
  does today.
- No test expects what a log line looks like, ever. A log is for a person
  and is reworded freely.
- Before every hand-off: `gofmt -l .` silent, `go vet ./...` and
  `go test ./...` clean.

## Editing files

Change project files only with the edit tool, one visible edit at a time.
Never with a script: no `sed -i`, no awk, python or perl rewrite, no
heredoc or redirect into a file, however repetitive the change. The owner
edits the same files at the same time and reviews discrete edits. The one
exception is a one-off the owner approved beforehand. Scripts that only
read are fine.

## Commits and releases

Agents never commit, tag or push; the working tree is the hand-off. Commit
messages, when asked for, follow the standard library: "where: imperative
what", as in `yaml: keep comments when a field is removed`.

Distribution is `script/install.sh`, served at `https://adfile.dev/install`,
and `go install`. `ADFILE_INSTALL_DIR` and `ADFILE_VERSION` are the
script's whole contract; it never uses `sudo` or edits a shell's
configuration.

A release is a tag `v<X>` pushed by hand. The release workflow requires CI
to pass and `go.mod` to have no `replace`, then GoReleaser builds
`adfile_<version>_<os>_<arch>` archives, whose names the script parses,
with a zip for Windows, which no script installs and whose tests CI
runs and does not yet require to pass,
`adrelay_<version>_linux_<arch>` archives of the relay, and
`checksums.txt` of them all. Nothing in the tree carries the version: a
release build is given the tag's, `go install` reports the module's, a
checkout reports `devel`, all through `ad version`; the relay says its
own in the first line it logs.
