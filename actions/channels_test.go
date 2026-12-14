package actions

import (
	"net/url"
	"testing"
)

func TestRouteChannelMessageUsesLongestBotName(t *testing.T) {
	bots := []channelBot{
		{ID: "head", Name: "总裁", Role: "head"},
		{ID: "ops", Name: "运维", Role: "worker"},
		{ID: "lead", Name: "运维主管", Role: "lead"},
	}
	selected, text := routeChannelMessage("@运维主管 检查磁盘", bots)
	if selected == nil || selected.ID != "lead" {
		t.Fatalf("selected = %#v", selected)
	}
	if text != "检查磁盘" {
		t.Fatalf("text = %q", text)
	}
	selected, text = routeChannelMessage("普通消息", bots)
	if selected != nil || text != "普通消息" {
		t.Fatalf("unexpected default route: %#v %q", selected, text)
	}
	selected, _ = routeChannelMessage("@运维同事", bots)
	if selected != nil {
		t.Fatalf("partial name should not match: %#v", selected)
	}
}

func TestParseSlackWebhookForms(t *testing.T) {
	challenge, err := ParseSlackWebhook([]byte(`{"type":"url_verification","challenge":"abc"}`))
	if err != nil || challenge.Kind != "challenge" || challenge.Challenge != "abc" {
		t.Fatalf("challenge = %#v, err=%v", challenge, err)
	}
	event, err := ParseSlackWebhook([]byte(`{
	  "type":"event_callback","team_id":"T1",
	  "event":{"type":"app_mention","user":"U1","text":"<@B1> 你好","channel":"C1","ts":"1.2"}
	}`))
	if err != nil || event.Kind != "event" || event.Event == nil || event.TeamID != "T1" {
		t.Fatalf("event = %#v, err=%v", event, err)
	}
	payload := `{
	  "type":"block_actions","team":{"id":"T1"},"user":{"id":"U1"},
	  "channel":{"id":"C1"},"container":{"thread_ts":"1.1"},"message":{"ts":"1.2"},
	  "response_url":"https://hooks.slack.test/action",
	  "actions":[{"action_id":"ap","value":"123e4567-e89b-12d3-a456-426614174000"}]
	}`
	action, err := ParseSlackWebhook([]byte("payload=" + url.QueryEscape(payload)))
	if err != nil || action.Kind != "action" || action.Action == nil || action.Action.ActionID != "ap" {
		t.Fatalf("action = %#v, err=%v", action, err)
	}
	if action.Action.RootTS != "1.1" || action.Action.Channel != "C1" {
		t.Fatalf("action routing = %#v", action.Action)
	}
}

func TestInboxMessageBuildsApprovalButtons(t *testing.T) {
	action := "send"
	text, rows := inboxMessage("approval", &action, "发送周报", nil, "总裁", "item-id")
	if text == "" || len(rows) != 1 || len(rows[0]) != 2 {
		t.Fatalf("message = %q, rows = %#v", text, rows)
	}
	if rows[0][0]["callback_data"] != "ap:item-id" || rows[0][1]["callback_data"] != "rj:item-id" {
		t.Fatalf("buttons = %#v", rows[0])
	}
}
