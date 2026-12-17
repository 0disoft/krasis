package filetransfer

// Edit is local intent only. The owner persists the edited copy before publishing it.
type Edit struct {
	Remove int
	Pause  bool
}

// PlanEdit accepts a queue ID for pause/resume, but only a pending item ID for
// removal. Active jobs must go through the transfer cancellation path.
func PlanEdit(action, id, queue string, pending bool, findPending func(string) int) (Edit, string) {
	switch action {
	case "QUEUE_PAUSE", "QUEUE_RESUME":
		if id != "" && queue == id && pending {
			return Edit{Remove: -1, Pause: action == "QUEUE_PAUSE"}, "ok"
		}
	case "QUEUE_REMOVE":
		if id != "" {
			if index := findPending(id); index >= 0 {
				return Edit{Remove: index}, "ok"
			}
		}
	default:
		return Edit{}, "invalid_request"
	}
	return Edit{}, "stale_offer"
}
