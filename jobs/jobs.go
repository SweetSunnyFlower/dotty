package jobs

import "app/actions"

var All = []any{
	actions.RunBotTask{},
	actions.DeliverInboxNotification{},
	actions.DeliverTaskCompletedNotification{},
}
