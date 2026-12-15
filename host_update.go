package main

// Reactive main-thread update helpers. In MyGo 1.0, Window.Update executes fn
// on the main thread without rebuilding the view automatically; each helper
// bumps the matching domain signal on hearthui.App so subscribed bindings
// update immediately.

func (h *appHost) updateUI(fn func()) {
	h.win.Update(func() {
		fn()
		h.app.Notify()
	})
}

func (h *appHost) updateScan(fn func()) {
	h.win.Update(func() {
		fn()
		h.app.NotifyScan()
	})
}

func (h *appHost) updateAI(fn func()) {
	h.win.Update(func() {
		fn()
		h.app.NotifyAI()
	})
}

func (h *appHost) updateAPI(fn func()) {
	h.win.Update(func() {
		fn()
		h.app.NotifyAPI()
	})
}

func (h *appHost) updateDB(fn func()) {
	h.win.Update(func() {
		fn()
		h.app.NotifyDB()
	})
}

func (h *appHost) updateDocker(fn func()) {
	h.win.Update(func() {
		fn()
		h.app.NotifyDocker()
		h.app.NotifyDrawers()
	})
}

func (h *appHost) updateForge(fn func()) {
	h.win.Update(func() {
		fn()
		h.app.NotifyForge()
	})
}

func (h *appHost) updateKube(fn func()) {
	h.win.Update(func() {
		fn()
		h.app.NotifyKube()
		h.app.NotifyDrawers()
	})
}

func (h *appHost) updateOps(fn func()) {
	h.win.Update(func() {
		fn()
		h.app.NotifyOps()
		h.app.Notify()
	})
}

func (h *appHost) updatePolling(fn func()) {
	h.win.Update(func() {
		fn()
		h.app.NotifyResources()
		h.app.NotifyAI()
		h.app.Notify()
	})
}

func (h *appHost) updateMCP(fn func()) {
	h.win.Update(func() {
		fn()
		h.app.NotifyAI()
		h.app.NotifyOps()
	})
}
