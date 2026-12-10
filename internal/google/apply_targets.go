package google

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"adfile.dev/adfile"
	"adfile.dev/adfile/iso"
)

// The queries of an apply that changes where a campaign is shown, or the
// assets shown with it or with an ad group.
const (
	targetRefsQuery = `SELECT campaign.id, campaign.status,` +
		` campaign_criterion.resource_name, campaign_criterion.type,` +
		` campaign_criterion.negative,` +
		` campaign_criterion.location.geo_target_constant,` +
		` campaign_criterion.language.language_constant` +
		` FROM campaign_criterion` +
		` WHERE campaign_criterion.type IN ('LOCATION', 'LANGUAGE')` +
		` AND campaign.status != 'REMOVED'`

	countriesQuery = `SELECT geo_target_constant.id,` +
		` geo_target_constant.country_code,` +
		` geo_target_constant.target_type` +
		` FROM geo_target_constant` +
		` WHERE geo_target_constant.target_type = 'Country'`

	campaignAssetRefsQuery = `SELECT campaign.id, campaign.status,` +
		` campaign_asset.resource_name, campaign_asset.status,` +
		` campaign_asset.field_type,` +
		assetFields +
		` FROM campaign_asset` +
		` WHERE campaign_asset.field_type IN (` + assetTypes + `)` +
		` AND campaign_asset.status != 'REMOVED'` +
		` AND campaign.status != 'REMOVED'`

	adGroupAssetRefsQuery = `SELECT campaign.status, ad_group.id,` +
		` ad_group.status, ad_group_asset.resource_name,` +
		` ad_group_asset.status, ad_group_asset.field_type,` +
		assetFields +
		` FROM ad_group_asset` +
		` WHERE ad_group_asset.field_type IN (` + assetTypes + `)` +
		` AND ad_group_asset.status != 'REMOVED'` +
		` AND ad_group.status != 'REMOVED'` +
		` AND campaign.status != 'REMOVED'`
)

// targetRef is a location or a language a campaign targets or excludes, and
// the name to remove it by.
type targetRef struct {
	resource string
	language bool
	negative bool

	// constant is the id of the location or of the language.
	constant integer
}

// assetRef is an asset shown with a campaign or an ad group, and the name
// of its link there.
type assetRef struct {
	resource string

	// field is the field of a block the asset is in, and block the asset
	// as the field has it, but for whether it is paused.
	field  string
	block  adfile.Block
	paused bool
}

// lookups is what an apply reads of an account to change targets and
// assets, each part when a change first needs it.
type lookups struct {
	search     func(query string) func(func(row, error) bool)
	customerID string

	// targets is the locations and languages of each campaign, by its id.
	targets map[string][]targetRef

	// countries is the id of each country's location, by its code.
	countries map[string]integer

	// languages is the id of each language, by its code.
	languages map[string]integer

	// campaignAssets and groupAssets are the assets of each campaign and
	// ad group, by its id.
	campaignAssets map[string][]assetRef
	groupAssets    map[string][]assetRef

	// temporary is the last of the negative ids that name, within the
	// request, what the request creates.
	temporary int

	// shared is the id of what campaigns share, by its section and its
	// name in the configuration, and made the name within the request
	// of each that the request creates, by section, a slash and name.
	shared map[string]map[string]string
	made   map[string]string

	// criteria is the keywords of each list of negative keywords, by
	// the list's id.
	criteria map[string][]keywordRef
}

// targetOperations makes the locations or the languages of a campaign those
// a field of the configuration lists: it removes the ones that are not
// listed and adds the ones that are not there. The fields share the
// campaign's locations between them: geo has the countries targeted,
// locations what else is targeted, and excluded_locations what is excluded.
func (l *lookups) targetOperations(c adfile.Change, f adfile.FieldChange, campaign string) (ops []operation, err error) {
	if l.targets == nil {
		l.targets = make(map[string][]targetRef)
		for r, err := range l.search(targetRefsQuery) {
			if err != nil {
				return nil, err
			}
			k := r.CampaignCriterion
			if k.Type != "LOCATION" && k.Type != "LANGUAGE" {
				continue
			}
			ref := targetRef{
				resource: k.ResourceName,
				language: k.Type == "LANGUAGE",
				negative: k.Negative,
			}
			name := k.Location.GeoTargetConstant
			if ref.language {
				name = k.Language.LanguageConstant
			}
			ref.constant, err = constantID(name)
			if err != nil {
				return nil, err
			}
			id := r.Campaign.ID.String()
			l.targets[id] = append(l.targets[id], ref)
		}
	}
	if l.countries == nil && f.Name != "languages" {
		l.countries = make(map[string]integer)
		for r, err := range l.search(countriesQuery) {
			if err != nil {
				return nil, err
			}
			if g := r.GeoTargetConstant; g.TargetType == "Country" {
				l.countries[g.CountryCode] = g.ID
			}
		}
	}
	if l.languages == nil && f.Name == "languages" {
		l.languages = make(map[string]integer)
		for r, err := range l.search(languagesQuery) {
			if err != nil {
				return nil, err
			}
			l.languages[r.LanguageConstant.Code] = r.LanguageConstant.ID
		}
	}
	isCountry := func(id integer) bool {
		for _, country := range l.countries {
			if country == id {
				return true
			}
		}
		return false
	}
	var (
		list, _ = f.To.([]any)
		desired []integer

		// mine says which of the campaign's targets the field has.
		mine func(targetRef) bool
		// constant is the resource name of a target's constant.
		constant = "geoTargetConstants/%d"
		// body is the field of a criterion that names the constant.
		body = func(name string) operation {
			return operation{
				"location": operation{
					"geoTargetConstant": name,
				},
			}
		}
	)
	switch f.Name {
	case "geo":
		// Without a location a campaign is shown everywhere, which nobody
		// means by an empty list.
		if len(list) == 0 {
			return nil, fmt.Errorf(
				"google ads: campaign %q: geo: a campaign without a country is shown in all of them; list at least one",
				c.Path,
			)
		}
		for _, e := range list {
			code, _ := e.(string)
			id, has := l.countries[code]
			if !has {
				return nil, fmt.Errorf(
					"google ads: campaign %q: geo: no country %q",
					c.Path, code,
				)
			}
			desired = append(desired, id)
		}
		mine = func(t targetRef) bool {
			return !t.language && !t.negative && isCountry(t.constant)
		}
	case "languages":
		for _, e := range list {
			// A change has a language by its code of ISO 639-1, as the
			// configuration does.
			code, _ := e.(string)
			id, has := l.languages[languageCode(iso.Language(code))]
			if !has {
				return nil, fmt.Errorf(
					"google ads: campaign %q: languages: no language %q",
					c.Path, code,
				)
			}
			desired = append(desired, id)
		}
		mine = func(t targetRef) bool {
			return t.language
		}
		constant = "languageConstants/%d"
		body = func(name string) operation {
			return operation{
				"language": operation{
					"languageConstant": name,
				},
			}
		}
	case "locations", "excluded_locations":
		for _, e := range list {
			location, _ := e.(map[string]any)
			id, _ := location["id"].(int64)
			desired = append(desired, integer(id))
		}
		excluded := f.Name == "excluded_locations"
		mine = func(t targetRef) bool {
			if t.language || t.negative != excluded {
				return false
			}
			return excluded || !isCountry(t.constant)
		}
	}
	there := make(map[integer]bool)
	for _, t := range l.targets[c.ID] {
		if !mine(t) {
			continue
		}
		there[t.constant] = true
		if !slices.Contains(desired, t.constant) {
			ops = append(ops, operation{
				"campaignCriterionOperation": operation{
					"remove": t.resource,
				},
			})
		}
	}
	for _, id := range desired {
		if there[id] {
			continue
		}
		create := body(fmt.Sprintf(constant, id))
		create["campaign"] = campaign
		if f.Name == "excluded_locations" {
			create["negative"] = true
		}
		ops = append(ops, operation{
			"campaignCriterionOperation": operation{
				"create": create,
			},
		})
	}
	return ops, nil
}

// assetChange describes the assets of a sort that a campaign or an ad group
// is to have.
type assetChange struct {
	// kind is the operation's on a link, and parent the field of a link
	// that names what it is to, whose name is resource and id id.
	kind     string
	parent   string
	resource string
	id       string

	// field is the field of the block, and desired its value in the
	// configuration.
	field   string
	desired any

	// created says that the request creates the campaign or the ad group,
	// which so has no asset yet.
	created bool
}

// assetOperations makes the sitelinks, the callouts or the snippets of a
// campaign or an ad group those the configuration lists: it takes away the
// ones that are not listed, pauses or resumes the ones that are, and
// creates and links the ones that are not there. An asset is not changed,
// as the API has it fixed once made: another text or URL is another asset.
func (l *lookups) assetOperations(c assetChange) (ops []operation, err error) {
	assets := &l.campaignAssets
	query := campaignAssetRefsQuery
	if c.parent == "adGroup" {
		assets = &l.groupAssets
		query = adGroupAssetRefsQuery
	}
	if *assets == nil && !c.created {
		*assets = make(map[string][]assetRef)
		for r, err := range l.search(query) {
			if err != nil {
				return nil, err
			}
			link, id := r.CampaignAsset, r.Campaign.ID
			if c.parent == "adGroup" {
				link, id = r.AdGroupAsset, r.AdGroup.ID
			}
			ref := assetRef{
				resource: link.ResourceName,
				field:    assetField(link.FieldType),
				paused:   link.Status == "PAUSED",
			}
			var ok bool
			ref.block, ok = assetBlock(r, link.FieldType)
			if !ok {
				continue
			}
			(*assets)[id.String()] = append((*assets)[id.String()], ref)
		}
	}
	var (
		list, _ = c.desired.([]any)
		kept    = make([]bool, len(list))
	)
	for _, a := range (*assets)[c.id] {
		if a.field != c.field || c.created {
			continue
		}
		i := -1
		for j, e := range list {
			block, _ := e.(map[string]any)
			if !kept[j] && sameAsset(block, a.block) {
				i = j
				break
			}
		}
		if i < 0 {
			ops = append(ops, operation{
				c.kind: operation{
					"remove": a.resource,
				},
			})
			continue
		}
		kept[i] = true
		block, _ := list[i].(map[string]any)
		if paused, _ := block["paused"].(bool); paused != a.paused {
			var u update
			u.set("status", status(paused))
			ops = append(ops, u.op(c.kind, a.resource)...)
		}
	}
	for i, e := range list {
		if kept[i] {
			continue
		}
		block, _ := e.(map[string]any)
		l.temporary--
		asset := fmt.Sprintf("customers/%s/assets/%d", l.customerID, l.temporary)
		create := operation{
			"resourceName": asset,
		}
		fieldType := ""
		switch c.field {
		case "sitelinks":
			fieldType = "SITELINK"
			sitelink := operation{
				"linkText": block["text"],
			}
			for _, name := range []string{"description1", "description2"} {
				if v, has := block[name]; has {
					sitelink[name] = v
				}
			}
			create["sitelinkAsset"] = sitelink
			if u, has := block["url"]; has {
				create["finalUrls"] = []any{u}
			}
		case "callouts":
			fieldType = "CALLOUT"
			create["calloutAsset"] = operation{
				"calloutText": block["text"],
			}
		case "snippets":
			fieldType = "STRUCTURED_SNIPPET"
			create["structuredSnippetAsset"] = operation{
				"header": block["header"],
				"values": block["values"],
			}
		}
		ops = append(ops,
			operation{
				"assetOperation": operation{
					"create": create,
				},
			},
			operation{
				c.kind: operation{
					"create": operation{
						c.parent:    c.resource,
						"asset":     asset,
						"fieldType": fieldType,
						"status":    status(block["paused"]),
					},
				},
			},
		)
	}
	return ops, nil
}

// sameAsset reports whether two assets are the same in everything but
// whether they are paused, which is of the link and not of the asset.
func sameAsset(a, b adfile.Block) bool {
	content := func(block adfile.Block) string {
		block = maps.Clone(block)
		delete(block, "paused")
		p, err := json.Marshal(block)
		if err != nil {
			return ""
		}
		return string(p)
	}
	return content(a) == content(b)
}

// assetBlock is the asset of a row as a block has it, without whether it is
// paused; ok is false for an asset of a type no block has.
func assetBlock(r row, fieldType string) (block adfile.Block, ok bool) {
	a := r.Asset
	block = adfile.Block{}
	switch fieldType {
	case "SITELINK":
		block["text"] = a.SitelinkAsset.LinkText
		if len(a.FinalURLs) > 0 {
			block["url"] = a.FinalURLs[0]
		}
		if d := a.SitelinkAsset.Description1; d != "" {
			block["description1"] = d
		}
		if d := a.SitelinkAsset.Description2; d != "" {
			block["description2"] = d
		}
	case "CALLOUT":
		block["text"] = a.CalloutAsset.CalloutText
	case "STRUCTURED_SNIPPET":
		block["header"] = a.StructuredSnippetAsset.Header
		values := make([]any, len(a.StructuredSnippetAsset.Values))
		for i, v := range a.StructuredSnippetAsset.Values {
			values[i] = v
		}
		block["values"] = values
	default:
		return nil, false
	}
	return block, true
}

// assetFieldNames is the fields of a campaign's or an ad group's block that
// hold assets that Apply sets. Images are read and not set.
var assetFieldNames = []string{"sitelinks", "callouts", "snippets"}

// isAssetField reports whether a field of a block holds assets.
func isAssetField(name string) bool {
	return slices.Contains(assetFieldNames, name)
}

// isTargetField reports whether a field of a campaign holds locations or
// languages.
func isTargetField(name string) bool {
	return slices.Contains([]string{"geo", "languages", "locations", "excluded_locations"}, name)
}
