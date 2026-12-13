# TODO

What adfile does not do yet, what of it has not met a real account, and
what is not known of the platforms' APIs.

## Every platform

- **`ad apply` applies the whole plan.** It has no `--platform`, as
  `ad plan` has.
- **The schema is served nowhere.** An editor is given a file that
  `ad schema` printed, and it is printed again after an upgrade.
- **The schema says nothing of a link**: that a group a campaign uses,
  an ad it attaches or an asset a block names is there.
- **A renamed object is only hinted at** by the plan. Telling the lock is
  by hand, with `ad mv`.
- **A campaign is in one file whole**: its `google:` block cannot be in
  one file and its `reddit:` block in another.
- **A name defined in two files** is an error that names the two files
  and no line.
- **One UTM medium for every platform**: it differs by platform only with
  `${platform}` in it, or written on each campaign.
- **Assets are locked per platform, not per account.** With two accounts
  of one platform, an asset uploaded to one is taken to be in the other.
- **No check of an image before it is sent**: size, aspect ratio, format.
- **`ad fix` has three rules** and no more. It does not unwrap a list
  written on one line, lift countries that most campaigns have and not
  all, or write a UTM parameter to the defaults. An object written on one
  line, in braces, is left, and it says so. Of ads or groups that are the
  same it keeps the first by name. The files are written before the lock,
  each whole, and not all or none.
- **No `ad tidy`** to take out of the lock a path of an object the
  platform no longer has: the plan passes over it and nothing forgets it.
- **No keychain** for the credentials: a passphrase is asked for by every
  command, or the settings are encrypted to a key file.
- **Releases are not signed**: the checksums say a download is whole and
  not who made it.

## Google Ads

- **Search campaigns only.** A campaign of another type (Performance Max,
  Display, Demand Gen, Video, Shopping) is read with its budget, bidding
  and targets, and nothing under it; none is created.
- **Responsive search ads only.** An ad of another type is said not to be
  imported.
- **The images of a campaign or an ad group are read and never set**: the
  API does not link them. The plan shows where they differ. A paused
  image link has no place in the configuration, and import says so.
- **Shared budgets and shared negative keyword lists are unproven on a
  real account**: what apply sends for them is from the reference, and
  was checked against a fake. The reference does not say that a
  campaign's `campaign_budget` may be set on a campaign that is there,
  nor what removing a budget or a list that campaigns still have does.
- **A campaign's own budget is left in the account** when the campaign
  takes a shared one.
- **A shared budget by another period than the day** is not made or
  changed.
- **Other shared objects are not managed**: portfolio bidding
  strategies, shared sets of another type than negative keywords, and
  the account's own sitelinks, callouts, snippets, tracking template
  and URL suffix. Import says where it meets a strategy or one of the
  account's. Apply refuses to change a portfolio strategy's target.
- **Switching a bidding strategy** of a campaign that is there is not
  applied.
- **Chinese is not a campaign's language**: Google has it as two, and
  `languages` has one. Import says where it meets either, and
  `languages: [zh]` is refused by apply.
- **Not read**: keyword-level bids and URLs, ad schedules, bid
  adjustments, audiences, conversion goals, radius targets, and a
  location's "presence or interest" option.
- **Keywords, sitelinks, callouts and snippets are compared as lists**,
  by what they say, with no ids of their own in the lock.
- **A structured snippet's header** is any text; Google has a fixed list.

## Reddit Ads

- **Text and image posts only.** An ad that shows a video or a carousel
  is said not to be imported, and none is created.
- **An ad's post is not changed**: its headline, text, image, button,
  shown URL and whether it takes comments. The plan shows where they
  differ, and apply lists them as not applied.
- **A new image needs an address**, the asset's `url`: Reddit fetches an
  image and takes no upload. That the address serves the asset's file is
  not checked.
- **A text ad has no click URL**: Reddit refuses one. An ad written with
  a `url` is listed and not made, and `utm` is not applied to it.
- **A campaign with a budget of its own is not created**: that takes a
  pixel and a goal on the campaign. A budget on each ad group is.
- **A budget's period is not changed**, from a day's to a lifetime's.
- **A campaign's `geo` or `languages` is set on every ad group of it**,
  also on one that writes `geolocations` of its own, which the next plan
  then shows as to change.
- **Removing is as far as Reddit removes.** A campaign is archived. An ad
  that runs, or was changed in the last three hours, is paused and kept
  in the lock, and a later apply removes it.
- **Nothing is checked before the first change is made**, and apply
  stops at the first failure. A post whose ad was not made is left on
  Reddit; the error says which, and the next apply makes another.
- **`url_parameters` written by hand** in another order than source,
  medium, campaign, term, content, id is always shown as to change.
- **Import writes each ad's `utm` whole**; `ad fix`, run after, lifts
  what is shared.
- **Not read**: a campaign's schedule and funding instrument, an ad
  group's hours of the week, device models and saved audience, and an
  ad's event trackers.
- **A request refused for its rate** (429) is not tried again.

## OpenAI Ads

- **No language targeting**: a campaign's `languages` are listed as not
  applied on every plan, inherited ones too.
- **One key, one account.** Two OpenAI accounts in a configuration would
  take two keys, and there is a place for one.
- **Not imported and not created**: an ad of several images, a campaign
  of a product feed or of hotels.
- **Bidding is the specification's**: `fixed_bid`, `automated_bid`,
  `maximize_clicks`, `maximize_conversions`, and the targets,
  `target_cpc` and `target_cpa`, whose amount is the target. Until
  2027 OpenAI may make a target of a fixed bid it is given, as its
  docs say: the plan then shows the strategy differing, and the file
  is to say the target (`ad pull`).
- **Not read or set**: custom audiences, which are sent back as they
  were; their bid multipliers, which a change of an ad group's bid may
  drop; an image's crop; the landing page configuration. Conversion
  events are set where a campaign is made and not changed.
- **An ad's image that is taken out** is sent as a card without one,
  which may be refused.
- **Removing archives**, which cannot be undone.
- **No request is tried again**, and none has an idempotency key: a
  create that timed out and was made is made twice by the next apply.

## Meta Ads

- **Ads that show a link with one image only.** One that shows a video,
  several links, the products of a catalog, several texts to choose
  among or a post that is there already is said not to be imported.
- **A changed ad leaves its old creative in the account**: a creative
  is never changed, so the ad is given a new one.
- **Languages are locales by their numbers**, the ad set's `locales`. A
  campaign's `languages` are said not to be applied.
- **Targeting by countries, age, gender, placement, device and custom
  audience.** Regions, cities, interests and behaviours are kept as the
  account has them and are no field; import says where it meets them.
- **No `promoted_object`**, so an ad set that optimizes for a
  conversion, an app or a Page cannot be made, and none of
  `attribution_spec`.
- **Not taken away once set**: a budget, a bid strategy or amount, a
  destination, a start and Advantage+ audience. Moving a budget between
  a campaign and its ad sets is by hand.
- **No check before an apply**, though the API can check some requests:
  changes are made one at a time, and the first that fails stops the
  rest.
- **No conversions in stats**, and whole days only.
- **No sign-in**: the token is made by hand, for a system user.
- **No request is tried again**, and the API's limits on requests are
  not read.

## Stats

- **No totals**: of a platform, of a currency, or of a campaign's groups.
- **No breakdown** by day, country, keyword or device, and no comparison
  with the period before.
- **No week, month or weekday** is a time: `--since` takes none of "last
  week", "monday".
- **Conversions are one number**, the platform's own count, and their
  value is not read.
- **Whole days** of the account's time zone for an ad on Google and for
  everything on OpenAI; the command says the period it read.
- **A time zone that is not whole hours from UTC** has the period start
  and end up to an hour off on Google, and the hour a clock is set back
  in is counted once.
- **An object that was removed** is shown under the platform's name for
  it, as the lock has forgotten it.
- **On Google, an object the report has no row of** is shown empty where
  the lock has it and not at all where it does not.

## Not tried on a real account

Each passes its tests against a fake of the API written from the docs.

- **Google**: reading an account's images; `with` on a link and `utm`;
  changing a budget, bidding targets, networks, keywords, negative
  keywords, locations, languages, callouts, snippets, and an ad's text,
  URL and paths. A sitelink has been changed for real, and objects
  removed.
- **Reddit**: changing a campaign's fields, its `languages` and an ad's
  fields; removing an ad group; the pause of an ad that runs and its
  removal after; an image by the asset's `url`; a bid with an amount, a
  lifetime budget, a pixel, and most of an ad group's targeting.
- **OpenAI**: creating, uploading an image, a campaign's targeting, a
  bid, an ad's card, pausing, archiving, and stats by group and by ad.
- **Meta**: all of it. No request has met Meta.
- **`ad mv`**, and **`ad fix`** on a configuration of a real account that
  had anything to fix.

## Not known of the APIs

- **Reddit**: whether an archived campaign is deleted later or can be
  brought back; whether a report takes `KEY_CONVERSION_TOTAL_COUNT` of
  an account with no pixel; whether `ends_at` is the hour a report stops
  before; whether a report's next page is asked for as the first was.
- **OpenAI**: the shape of an error; how a report's fields are named,
  which the reference and the guide write in two ways; whether a list of
  ads says where an image is served; whether a change of an ad's card
  has the ad reviewed again.
- **Meta**: whether an ad's `creative` can be set on an ad that is
  there; that a token's ad accounts are `me/adaccounts`, whose page of
  the reference does not load; whether a campaign's budgets are in the
  least unit of the currency as an ad set's bid is; what `age_max` an
  ad set given none reads back; whether an ad set's targeting is
  replaced whole; whether the lists of ad sets and ads leave out what
  is deleted; what an upload of an image answers, of which the
  reference has the type and no example; how the fields of a report's
  names are called; in which time zone a report's days are.
