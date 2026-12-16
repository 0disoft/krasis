// Package filetransfer holds the transport-independent transfer scheduling policy.
package filetransfer

// Progress counts consecutive verified advances for one job. A response that
// repeats an offset, changes jobs or loses idle eligibility withdraws the boost.
type Progress struct {
	id       string
	offset   int64
	advances int
}

func (p *Progress) Advance(id string, offset int64, eligible bool) bool {
	if !eligible || id == "" || offset < 0 {
		*p = Progress{}
		return false
	}
	if p.id != id || offset <= p.offset {
		p.advances = 0
	} else {
		p.advances = min(p.advances+1, 3)
	}
	p.id, p.offset = id, offset
	return p.advances == 3
}
