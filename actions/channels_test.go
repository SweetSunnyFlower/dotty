package actions

import (
	"strings"
	"testing"
)

func TestInboxNotificationIncludesActionLink(t *testing.T) {
	action := "send"
	notice := inboxNotification(
		"workspace-1", "https://dotty.test/", "approval", &action, "发送周报", nil, "总裁",
	)
	if notice.Title != "Dotty · 待你审批" || !strings.Contains(notice.Text, "发送周报") || !strings.Contains(notice.Text, "总裁") {
		t.Fatalf("notice = %#v", notice)
	}
	if notice.LinkURL != "https://dotty.test/workspace/workspace-1#waiting" || notice.LinkTitle != "打开 Dotty 处理" {
		t.Fatalf("link = %q %q", notice.LinkURL, notice.LinkTitle)
	}
}

func TestQuestionAndAccessNotificationsHaveUsefulTitles(t *testing.T) {
	question := inboxNotification("w1", "https://dotty.test", "question", nil, "选 A 还是 B？", map[string]any{"text": "请选择"}, "研究员")
	if question.Title != "Dotty · 待你回答" || !strings.Contains(question.Text, "请选择") {
		t.Fatalf("question = %#v", question)
	}
	access := inboxNotification("w1", "https://dotty.test", "access", nil, "申请读取仓库", map[string]any{"app_name": "GitHub"}, "工程师")
	if access.Title != "Dotty · 权限申请" || !strings.Contains(access.Text, "GitHub") {
		t.Fatalf("access = %#v", access)
	}
}

func TestConnectionTestNotificationNamesProvider(t *testing.T) {
	notice := connectionTestNotification("w1", "研发办公室", "feishu", "https://dotty.test")
	if !strings.Contains(notice.Text, "飞书") || !strings.Contains(notice.Text, "研发办公室") {
		t.Fatalf("notice = %#v", notice)
	}
}
