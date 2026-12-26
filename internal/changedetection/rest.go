package changedetection

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// A leftover is an option that webb has nothing for, with what is said when a watch has
// it.
type leftover struct {
	name  string
	means string
	kind  leftKind
}

type leftKind int

const (
	own    leftKind = iota // of the watch alone
	usual                  // of the watch, and on unless somebody has turned it off
	shared                 // of its groups too
)

var leftovers = []leftover{
	{"check_unique_lines", "webb tells of a line that was there before, but for one that only moved", own},
	{"extract_lines_containing", "webb compares all lines, so it tells more. page.include takes the elements that matter, and page.fields single values", shared},
	{"extract_text", "webb compares whole lines, so it tells more. page.fields takes a value on its own, by a selector", shared},
	{"filter_failure_notification_send", "webb always tells when a page cannot be read three times in a row", usual},
	{"filter_text_added", "webb tells of what is added, too", usual},
	{"filter_text_removed", "webb tells of what is removed, too", usual},
	{"filter_text_replaced", "webb tells of what is replaced, too", usual},
	{"history_snapshot_max_length", "webb keeps what it read for 30 days, or as keep_days says", own},
	{"ignore_status_codes", "for webb a page that answers with an error cannot be read, and it says so", own},
	{"link_to_open", "webb's messages lead to the page itself", own},
	{"notification_body", "webb writes its messages itself, with the difference in them", shared},
	{"notification_screenshot", "webb's messages hold a picture where screenshots are compared, as page.formats: [screenshot] has it", own},
	{"notification_title", "webb writes its messages itself", shared},
	{"remove_duplicate_lines", "webb compares all lines, also those that come twice", own},
	{"sort_text_alphabetically", "webb compares lines where they stand. A line that only moved is no change for it", own},
}

// others are the options of a watch or a group that this package reads elsewhere, and
// those that hold no wish: what was seen, and how changedetection.io shows it.
var others = strings.Fields(`
	body browser_steps conditions conditions_match_logic content-type css_filter date_created fetch_backend
	fetch_backend_group_mode headers ignore_text in_stock_only include_filters llm_change_summary llm_intent
	method minutes_between_check
	notification_group_mode notification_muted notification_urls overrides_watch page_title paused
	processor processor_config_image_ssim_diff processor_config_restock_diff processor_group_mode proxy proxy_group_mode restock_settings
	subtractive_selectors tag tags text_should_not_be_present time_between_check time_between_check_group_mode
	time_between_check_use_default time_schedule_limit title track_ldjson_price_data trigger_text url
	url_match_pattern uuid webdriver_delay webdriver_js_execute_code

	follow_price_changes notification_format price_change_max price_change_min price_change_threshold_percent
	render_anchor_tag_content strip_ignored_lines trim_text_whitespace

	browser_steps_last_error_step check_count consecutive_filter_failures extract_title_as_title favicon fetch_time
	has_ldjson_price_data history in_stock last_changed last_check_status last_checked last_error
	last_filter_config_hash last_notification_error last_viewed llm_backend_profile llm_change_summary_mode
	llm_evaluation_cache llm_last_tokens_used llm_tokens_used_cumulative newest_history_key notification_alert_count
	previous_md5 previous_md5_before_filters remote_server_reply restock use_page_title_in_list viewed was_edited
	`)

// rest speaks of the options that nothing else has spoken of.
func (d *draft) rest() {
	for _, one := range leftovers {
		there := d.set(one.name)
		if one.kind == usual {
			there = !d.is(one.name, true)
		}
		for _, group := range d.groups {
			// What a group says of messages counts when it sends some.
			if one.kind == shared && (sends(group) != "" && sends(group) != "off" || !strings.HasPrefix(one.name, "notification_")) {
				there = there || group.set(one.name)
			}
		}
		if there && !(one.name == "notification_screenshot" && d.pictured()) {
			d.leave(one.name, "%s", one.means)
		}
	}
	unknown := map[string]bool{}
	for _, o := range append([]options{d.options}, d.groups...) {
		for name := range o {
			if o.set(name) && !slices.Contains(others, name) && !slices.ContainsFunc(leftovers, func(l leftover) bool { return l.name == name }) {
				unknown[said(name)] = true
			}
		}
	}
	if len(unknown) > 0 {
		d.leave(quoted(slices.Sorted(maps.Keys(unknown))...), "webb does not know what it means. It is of a plugin, or of another version of changedetection.io than webb knows")
	}
}

// about is what stands at the top of the file.
func (b *Backup) about(f *File, to *destinations, by *proxies, whole bool) []string {
	out := []string{"Made by \"webb import changedetection\" from " + count(len(b.watches), "watch") + " of changedetection.io."}
	add := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }
	if len(f.Out) > 0 {
		add("NOT WATCHED: %s, written as comments with the reason. To have one watched, change what it says and take away the # before its lines.", count(len(f.Out), "watch"))
	}
	add("What did not come over is said at each monitor: look for \"left out\".")
	for _, one := range b.Unread {
		add("COULD NOT BE READ and is missing here: %s.", one)
	}
	add("Look through the addresses before others see this file: webb knows a secret in one only by the name of its parameter.")
	if f.Hidden {
		add("Fill in the values that are …, for webb monitor apply refuses them. The file then holds secrets.")
	}

	if len(to.all) > 0 {
		out = append(out, "", "Messages go to these names, whose addresses the server reads from its environment:")
		out = append(out, to.about()...)
	}
	if len(by.all) > 0 {
		out = append(out, "", "Pages are read through the proxies of these names, whose addresses the server reads from its environment as well. Take page.proxy out where one stood for the direct way:")
		out = append(out, by.about()...)
	}
	if f.model {
		out = append(out, "", "notify_about and notify_summary ask a language model, which the server reads from its environment too: WEBB_MODEL_URL is the address of the provider's API, WEBB_MODEL the model's name there, and WEBB_MODEL_KEY your key. What changedetection.io had for them is not taken out of the backup.")
	}

	out = append(out, "", "For all of them:")
	if whole {
		add("- content: all compares the whole page, as changedetection.io does. Without it, webb compares the main content, without menus and footers.")
	}
	a := b.application
	if !a.is("render_anchor_tag_content", false) {
		add("- webb compares the addresses of links too.")
	}
	add("- The first check tells nobody: it says what later ones are compared with. What changedetection.io has seen stays there.")
	add("- Requests say that they are webb's, and not a browser's. A site may answer that differently.")
	if f.login {
		add("- Where a cookie or what is typed is a login, webb session login makes one that lasts longer. page.session names it, in place of the header Cookie and of the steps.")
	}
	if a.is("all_paused", false) {
		add("- All checks were paused in changedetection.io. These begin once the file is applied.")
	}
	if a.is("all_muted", false) {
		add("- All messages were turned off in changedetection.io, so there is no notify here. What is found is in webb changes.")
	} else if a.is("notifications_paused", false) {
		add("- Messages were held back in changedetection.io for the time being. These are sent.")
	}
	if b.proxied() {
		add("- The pages without a page.proxy went through a proxy, too: WEBB_PROXY in the server's environment takes its address.")
	}
	if a.is("empty_pages_are_a_change", false) {
		add("- empty_pages_are_a_change is left out: for webb a page without content cannot be read, and it says so.")
	}
	if a.set("ignore_status_codes") {
		add("- ignore_status_codes is left out: for webb a page that answers with an error cannot be read, and it says so.")
	}
	if a.set("history_snapshot_max_length") {
		add("- history_snapshot_max_length is left out: webb keeps what it read for 30 days, or as keep_days says.")
	}
	if len(a.list("notification_errors_urls")) > 0 {
		add("- notification_errors_urls is left out: that a page cannot be read is told where its changes are.")
	}
	if n, ok := a.number("filter_failure_notification_threshold_attempts"); ok && n != 6 && n != 3 {
		add("- filter_failure_notification_threshold_attempts is left out: webb tells after three failures in a row.")
	}
	if b.wrote() {
		add("- The form of the messages is left out: webb writes them itself, with the difference in them.")
	}
	return out
}

// wrote reports whether the main settings have messages of the user's own.
func (b *Backup) wrote() bool {
	plain := func(text string) string { return strings.Join(strings.Fields(text), "") }
	title, body := plain(b.application.text("notification_title")), plain(b.application.text("notification_body"))
	return title != "" && !strings.HasPrefix(title, "ChangeDetection.ioNotification-") ||
		body != "" && body != "{{watch_url}}hadachange.---{{diff}}---" && body != "{watch_url}hadachange.---{diff}---"
}
