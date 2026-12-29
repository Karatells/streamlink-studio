package telegram

// For the tests outside the package.

const TestToken = tgTestToken

var NewFakeTG = newFakeTG

func (f *fakeTG) URL() string { return f.srv.URL }

func (t *Bot) UseServer(url string) { t.base = url }
