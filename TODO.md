# TODO

What adfile does not do yet, and what it does that has not been tried
against a real account.

## Tried only against the fake API

Each of these passes its tests and has never been sent to Google.

- Reading an account's images: the user's account has none.
- Uploading an asset: no platform does it yet. The plan's line for an upload
  and the lock's entry for it are there, and wait for a platform that takes
  one, such as Reddit or an ad of Google that is made of images.
- `ad mv`.
- `with` on a link, and `utm`.
- Changing a budget, bidding targets, networks, keywords, negative keywords,
  locations, languages, callouts, snippets, and an ad's text, URL and paths.
  A sitelink has been changed for real.
- Removing what is taken out of the configuration has been done for
  real, when it took `--delete`.

## Gaps

- **Assets are locked per platform, not per account.** With two accounts of
  one platform in a configuration, an asset uploaded to one is taken to be in
  the other.
- **The images of a Google campaign or ad group are read and never set.**
  Asked to link one, the API answers "The given field type is not supported
  to be added directly through asset links", and its reference has `AD_IMAGE`
  links as not mutable. The field is `ReadOnly`: the plan shows where it
  differs, and nothing is made of it.
- **A paused image link** has no place in the configuration: an image is
  named in a list and no more. Import says so where it meets one.
- **No check of an image before it is sent**: size, aspect ratio, format.
- **Chinese on Google Ads is not a campaign's language**: Google has it as
  two, `zh_CN` and `zh_TW`, by how it is written, and `languages` has the
  languages of ISO 639-1, where it is one. Import says where it meets
  either, and leaves it; `languages: [zh]` is refused by apply.
- **Shared objects are not managed**: portfolio bidding strategies, shared
  budgets, shared negative keyword lists, and the account's own sitelinks,
  callouts, snippets, tracking template and URL suffix. Import says where it
  meets one, but for shared negative keyword lists, which it does not look
  for. Apply refuses to change a shared budget and a target of a portfolio
  strategy.
- **Search campaigns only.** A campaign of another type is read with its
  budget, bidding and targets, and nothing under it; none is created.
- **Responsive search ads only.** An ad of another type is said not to be
  imported.
- **One UTM medium for every platform**: a `utm.medium` cannot differ by
  platform but by `${platform}` in it, or by writing it on each campaign.
- **A structured snippet's header** is any text; Google has a fixed list.
- **Keywords, sitelinks, callouts and snippets are compared as lists**, by
  what they say, and have no ids of their own in the lock.
- **Keyword-level bids and URLs** are not read.
- **Switching a bidding strategy** on a campaign that is there is not applied.
- **Ad schedules, bid adjustments, audiences, conversion goals, radius
  targets** and the "presence or interest" option of a location are not read.
- **A name defined in two files** is said with the two files, and without
  the line.
- **A campaign is in one file whole**: its `google:` block cannot be in one
  file and its `reddit:` block in another.
- **`ad fix` has three rules**: countries and languages that every
  campaign has written in the defaults, UTM parameters written where they
  are shared, and ads and groups that are the same made one. Not there: a
  list on one line, unwrapped; countries that most campaigns have and not
  all. It writes no UTM parameter to the defaults, and does not change an
  object that is written on one line, in braces, which it says.
  Of those that are the same the first by name is kept, whatever the
  names: a better one is given by hand, and `ad mv`. Ads that
  differ in their name on the platform alone are not the same. The files
  are written before the lock, each whole, and not all or none. It has
  not been run on a configuration of a real account that had anything to
  fix.
- **A renamed object is only hinted at**, by the plan, where the new one is as
  the old in all the configuration says.
- **`make lint`** has not been run: its `govulncheck` step needs the network.

## Stats

`ad stats --by ad` has been run against real accounts of both, for
a day that is whole in the Google account's time zone. Reddit took
`KEY_CONVERSION_TOTAL_COUNT` of an account that counts no conversions, and
Google returned a row for an ad with no impressions. A period that starts
within a day of the Google account has been read by the hour, for ad
groups, and had the day's numbers; a report by the hour has no row for
an object that did nothing.

- **Not known of Reddit**: whether a report takes `KEY_CONVERSION_TOTAL_COUNT`
  of an account that has no pixel; whether `ends_at` is the hour the
  report stops before, as it is taken to be; and whether the next page of a report is asked for as the first
  was, by a POST with the same body. Its reports are limited to 60
  requests a minute.
- **An object Google has no row of** is shown with nothing, from the lock,
  and one the lock does not have is then not shown: a report by the hour
  leaves out what did nothing.
- **An ad's numbers on Google are of whole days** of the account's time
  zone, as Google has no hours of an ad: the days the period has a part
  of, which the command says. A campaign's and an ad group's are to the
  hour.
- **A time zone that is not whole hours from UTC**, of the person or of a
  Google account, has the period start and end up to an hour off.
- **The hour a clock is set back in** is counted once on Google, as its
  two hours are one there.
- **No week, month or weekday** is a time: `--since` takes none of
  "last week", "monday".
- **No totals**: of a platform, of a currency, or of a campaign's groups.
- **No breakdown by day**, by country, by keyword or by device, and no
  comparison with the period before.
- **An object that was removed** has its numbers shown under the
  platform's name for it, as the lock has forgotten it.
- **Conversions are one number**: the platform's own count. Reddit's is of
  the conversions an account marks as key, Google's of those it includes
  in its conversions column, and their value is not read.
- **`--human` and `--no-color`** are flags of the formatter that do little
  here: no number of a row has a human form.

## Reddit

Sign-in, `import reddit` and `plan` have been run against a real account,
and a plan after an import shows no changes. Apply has changed a real ad
group's budget and its keywords, the latter by sending its targeting back
whole as it was read, nulls and all, which Reddit took.

A campaign's `geo` has been set on its ad group, and read back the same.

- **The rest of apply is tried only against the fake**: a campaign's
  fields, its `languages` set on each ad group, an ad's fields. Removing
  has removed three ads for real, by the
  status `DELETED`. Reddit refused it of a campaign, "A campaign must be
  archived before it can be deleted", and said the same of one it had just taken `ARCHIVED`
  for. So removing archives a campaign and no more: Reddit took that,
  and adfile reads an archived object as one that is not there. Not
  known: whether an archived campaign is deleted later, and how; whether
  it can be brought back; and removing an ad group on its own. Reddit
  refuses `DELETED` of an
  ad that was made or changed in the last three hours: "Cannot delete an
  ad that has been modified in the last 3 hours." adfile says so as
  Reddit does, and the lock keeps the ad, so the same apply does it later.
  It refuses it of an ad that runs too, "Cannot delete an ad that is
  running": such an ad is paused then, once. Not tried for real: that
  pause, and whether an ad paused so is deleted three hours after.
- **Creating has met Reddit**: a campaign with an objective and no more, an
  ad group with a daily budget, a bid without an amount, a community, a
  device and its campaign's countries, a text ad, and an ad that shows an
  image, each with its post, by the job. The image was one Reddit had, of
  another post, and was fetched from where Reddit serves it. Reddit
  refused an ad group without a `start_time`, so one that has none written
  is given the time it is made at. Not tried: an image by the asset's
  `url`, a bid with an amount, a lifetime budget, a pixel, and the rest of
  an ad group's targeting.
- **A new image needs an address**, the asset's `url`: Reddit fetches an
  image and takes none that is sent. The Ads API's reference and its guide
  to setting up a campaign have an image as `media: {type: URL, url}` and
  nothing else, and Reddit's general API has an upload for a community's
  own images only. adfile does not check that what is served at the
  address is the asset's file.
- **A post whose ad is not made is left on Reddit**: the error says which.
  The next apply makes another, and does not look for the one left.
- **A text ad has no url**: Reddit refuses a click URL and its parameters of
  an ad that shows a text post, which the API's reference does not say. One
  written with a `url` is listed and not made, and `utm` is not applied to
  one. Changing the `url` of one that is there is refused by Reddit.
- **A campaign with a budget of its own is not created**: that is Reddit's
  campaign budget optimization, which takes a pixel and a goal on the
  campaign. A budget on each ad group is.
- **Video and carousel ads are not created**, as they are not read.
- **An ad's post is not changed**: its headline, text, image, button, shown
  URL and whether it takes comments. The plan shows where they differ, and
  apply lists them as not applied.
- **A budget's period is not changed**, from a day's to a lifetime's: the
  API sets a goal's value only.
- **A campaign's `geo` or `languages` is set on every ad group of it**, also
  on one whose block has `geolocations` of its own, which the next plan
  then shows as to change. A campaign whose ad groups differ in places is
  read with no `geo`, so one that has both is never at rest.
- **Changes are not checked before the first is made**, as Reddit has no
  such request; adfile could at least read every object first.
- **Posts are read by the Posts API**, which the specification calls legacy
  beside Structured Posts.
- **Text and image posts only.** An ad that shows a video or a carousel is
  said not to be imported.
- **An image is known as its post's**, by the post's id, as a post names it
  only by a URL. One image shown by several posts is one asset, which the
  lock has a copy of for each post. Creating posts will want the ids of the
  creative asset library.
- **UTM parameters are read as one place's**, whether an ad has them in its
  URL or in Reddit's parameters of a click: `url` is without them, and
  import writes them as the ad's `utm`. Apply writes them in the URL it
  sends, as Reddit refused them beside it for a real campaign, "URL
  Parameters cannot be added to this campaign", which its reference does
  not explain. An apply that sets either on an ad that has them beside the
  URL moves them into it, by sending an empty list, which has not met
  Reddit and may have the ad reviewed again.
  `url_parameters` written by hand in another order than
  source, medium, campaign, term, content, id is always shown as to change.
- **Import writes each ad's `utm` whole**: what the ads of a group or a
  campaign share is lifted to it by `ad fix`, run after.
- **Not read**: a campaign's schedule and funding instrument, an ad group's
  hours of the week, the models of the devices it targets, its saved
  audience, and an ad's event trackers. An ad group's targeting is read
  whole otherwise, and has not met an account that uses most of it.
- **Requests that are refused for their rate** (429) are not tried again.

## OpenAI

Sign-in, import, a plan of no changes, an apply that set an ad group's
context hints and stats by campaign were run on a real account on
2026-12-02. The rest of apply (creating, an image, a campaign's
targeting, a bid, an ad's card, pausing and archiving) and stats by
group and by ad have not met OpenAI: they pass their tests
against a fake API written from the docs and the OpenAPI specification,
which were read that day (specification 2.3.0).

- **Languages that are inherited are not left in silence.** The rule of
  the defaults in `AGENTS.md` has a platform without a key say nothing of
  one a campaign inherits. OpenAI's `Narrow` lists `languages` as not
  applied whichever way a campaign has them, each plan, and `fix` does
  not lift languages to the defaults where a campaign of OpenAI alone
  writes none. Not seen yet, as no configuration with an OpenAI campaign
  has had languages.

- **The specification and the docs differ on how an ad group bids.** The
  docs have target strategies, `target_cpc` and `target_cpa` with a
  `target_micros`, and say that a fixed bid may be turned into a target;
  the specification has `fixed_bid`, `automated_bid`, `maximize_clicks`
  and `maximize_conversions` with a `max_bid_micros`, which is what the
  schema has. An ad group that bids by a target is read with whatever of
  that the API returns under those names, and no more.
- **Not known**: the shape of an error, which the specification does not
  describe, so the message of one may be shown as the answer whole;
  whether the names of a report's fields are taken as they are asked,
  `campaign.id` and `ad_group.impressions` beside `conversions`, which
  the reference and the guide write in two ways; whether a list of ads
  has where an image is served, or only an ad read alone does, which is
  read where the list has none; and whether a change of an ad's card has
  the ad reviewed again, as the docs suggest.
- **A campaign's `languages` are always listed as not applied**, where the
  configuration has any, by the defaults too: OpenAI targets none, and
  the plan compares them all the same.
- **Stats are of whole days** of the account's time zone, whatever the
  period: the API takes hours for what was shown and spent, and whole
  days alone for conversions, and adfile asks for all of it at once.
- **One key, one account.** Two OpenAI accounts in a configuration take
  two keys, and there is a place for one.
- **An ad of several images, a campaign of a product feed or of hotels**
  are said not to be imported, and none is created.
- **Not read or set**: custom audiences, though a campaign's are sent back
  as they were with its targeting; their bid multipliers, which a change
  of an ad group's bid does not send back and so may drop; a crop of an
  image; the landing page configuration; conversion events are read and
  set where a campaign is made, and not changed.
- **A removed image** of an ad is sent as a card without one, which may be
  refused.
- **No request is tried again**, and none is sent with an idempotency
  key: a create that timed out and was made is made twice by the next
  apply.
- **`url_parameters` and the click helpers are Reddit's, copied**: the two
  packages each have their own.

## Not started

- **Other Google campaign types**: Performance Max, Display, Demand Gen,
  Video, Shopping. Each needs the ad group and ad shapes of its type, as
  variants of the schema's enums, and most need more kinds of asset: logos,
  videos.
- **A keychain** to keep the credentials in, in place of a passphrase asked
  for by every command.
- **`ad tidy`**, to take out of the lock what is dead in it: a path
  an object had once, beside the one the configuration has it under, and
  a path of an object the platform no longer has, which the plan passes
  over and nothing forgets. Not a path that is only out of the
  configuration: that is an object to pause or remove, and apply's.
- **Signed releases**: a release has checksums of its archives and no
  signature, so they say a download is whole and not who made it.
