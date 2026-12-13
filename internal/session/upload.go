package session

type Upload struct {
	Spoiler                           bool
	Key, Name, Type, URL, Description string
	Size                              int64
}
