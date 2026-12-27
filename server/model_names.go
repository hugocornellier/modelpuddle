package main

// A model's display name is the name pages show for its tag: the display_name its row in
// model_params.json gives (a long registry tag such as
// hf.co/bartowski/Kwaipilot_KAT-Coder-V2.5-Dev-GGUF:Q4_K_M shows as KAT-Coder-V2.5-Dev),
// otherwise the tag itself. Only what a page shows changes: runs are stored, linked (modelURL),
// badged and sorted by the tag, and every page that shows the short name keeps the full tag in
// view as well (a tooltip on a board, a line on the profile). Adding an alias is one
// display_name on the model's row.

// modelDisplayName gives the name a page shows for a model tag.
func modelDisplayName(tag string) string {
	if m, ok := knownByTag(tag); ok && m.DisplayName != "" {
		return m.DisplayName
	}
	return tag
}

// modelAliasTag gives a model's full tag when it shows under another name, "" when it shows
// as its tag.
func modelAliasTag(tag string) string {
	if modelDisplayName(tag) == tag {
		return ""
	}
	return tag
}

// knownByTag finds a model's model_params.json row by tag alone (no digest: a display name
// belongs to the tag a page shows).
func knownByTag(tag string) (knownModel, bool) {
	return knownParams("", tag)
}
