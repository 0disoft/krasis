package peerupdate

import "time"

const (
	fileLinkTimeout = 3 * time.Second
	fileWaitingLink = "WAITING_LINK"
	fileResuming    = "RESUMING"
)

// Called with the files lock held. Status belongs to one transfer and is never
// stored in the checkpoint or sent over the management connection.
func (j *fileJob) waitingForLink(now time.Time) bool {
	return j.resumable && (j.State == fileSending || j.acceptedReceive()) &&
		(j.linkFailed || j.lastControl.IsZero() || now.Sub(j.lastControl) >= fileLinkTimeout)
}

func (j *fileJob) observeFileControl(now time.Time) {
	j.resuming = j.resuming || j.waitingForLink(now)
	j.lastControl, j.linkFailed = now, false
}

func (f *deviceFiles) fileLinkFailed(peer, id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, job := range []*fileJob{f.out, f.in[peer]} {
		if job != nil && job.Peer == peer && (id == "" || job.ID == id) &&
			job.resumable && (job.State == fileSending || job.acceptedReceive()) {
			job.linkFailed = true
		}
	}
}

func (f *deviceFiles) fileLinkWaiting(peer string, now time.Time) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return (f.out != nil && f.out.Peer == peer && f.out.waitingForLink(now)) ||
		(f.in[peer] != nil && f.in[peer].waitingForLink(now))
}
