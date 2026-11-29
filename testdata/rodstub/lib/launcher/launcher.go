package launcher

import "sync"

type Launcher struct{}

var lifecycleState = struct {
	sync.Mutex
	events []string
}{}

func ResetLifecycle() {
	lifecycleState.Lock()
	lifecycleState.events = nil
	lifecycleState.Unlock()
}

func Lifecycle() []string {
	lifecycleState.Lock()
	defer lifecycleState.Unlock()
	return append([]string(nil), lifecycleState.events...)
}

func recordLifecycle(event string) {
	lifecycleState.Lock()
	lifecycleState.events = append(lifecycleState.events, event)
	lifecycleState.Unlock()
}

func New() *Launcher                        { return &Launcher{} }
func (l *Launcher) Headless(bool) *Launcher { return l }
func (l *Launcher) MustLaunch() string      { return "ws://stub" }
func (l *Launcher) Launch() (string, error) { return "ws://stub", nil }
func (l *Launcher) Kill()                   { recordLifecycle("kill") }
func (l *Launcher) Cleanup()                { recordLifecycle("cleanup") }
