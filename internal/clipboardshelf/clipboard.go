package clipboardshelf

// PrivateMIME tells Krasis's Linux readers to skip shelf-owned clipboard contents.
const PrivateMIME = "application/x-krasis-local-clipboard"

// RemoteMIME distinguishes inbound selections from ordinary desktop copies.
const RemoteMIME = "application/x-krasis-remote-clipboard"
