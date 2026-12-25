package main

import (
	"math"
	"strings"
	"testing"
	"time"

	caution "github.com/nullentropy/caution"
)

func TestMatchUniforms(t *testing.T) {
	matches := []int{0, 5, 23, 24, 47, 48, gibMaxTow}
	u := matchUniforms(matches)
	words := []float64{u["u_m0"], u["u_m1"], u["u_m2"]}
	for i := 0; i <= gibMaxTow; i++ {
		w := words[i/matchBits]
		if float64(float32(w)) != w {
			t.Fatalf("u_m%d = %v does not survive a float32 uniform", i/matchBits, w)
		}
		want := false
		for _, m := range matches {
			want = want || m == i
		}
		if got := (int(float32(w))>>(i%matchBits))&1 == 1; got != want {
			t.Errorf("tower %d: matched %v, want %v", i, got, want)
		}
	}
}

type sceneClock struct{ at float64 }

func idleCity(t *testing.T) (*gibson, chan func(), *sceneClock) {
	t.Helper()
	queue := make(chan func(), 256)
	done := make(chan struct{})
	t.Cleanup(func() { close(done) })
	clock := &sceneClock{}
	g := newGibson(gibsonDeps{
		root:      caution.Panel(),
		app:       caution.Dock(),
		post:      func(fn func()) { queue <- fn },
		done:      done,
		theme:     func() string { return defaultTheme },
		onTarget:  func(string) {},
		setClock:  func(seconds float64) { clock.at = seconds },
		readClock: func(fn func(float64)) { queue <- func() { fn(clock.at) } },
	})
	g.root.Add(g.app)
	c := layoutCity(false, make([]entry, 9))
	g.towers, g.gridG = c.towers, c.grid
	g.w, g.h = 1280, 700
	g.orb = g.vantage(0.7)
	g.tgt, g.cam = g.orb, g.orb.toPose()
	g.nameLbl, g.findLbl = caution.Label(""), caution.Label("")
	g.sector, g.counts, g.targetL = caution.Label(""), caution.Label(""), caution.Label("")
	g.scene = caution.Shader(caution.FX{Frag: sceneFrag, Animate: true, Uniforms: g.uniforms(), Arrays: c.arrays()})
	g.overlay = caution.Panel().Kids(g.scene)
	g.lastAct = time.Now().Add(-time.Minute)
	return g, queue, clock
}

func until(t *testing.T, queue chan func(), what string, done func() bool) {
	t.Helper()
	deadline := time.After(3 * time.Second)
	for !done() {
		select {
		case fn := <-queue:
			fn()
		case <-deadline:
			t.Fatal(what)
		}
	}
}

func TestTake(t *testing.T) {
	g, queue, clock := idleCity(t)
	g.startIdle()
	clock.at = 3
	_, want := g.legB.at(3)

	g.take(nil)
	u := g.scene.Prop("uniforms").(map[string]float64)
	if u["u_rate"] != 0 {
		t.Fatal("the scene clock still runs after take")
	}
	until(t, queue, "the camera was never taken", func() bool { return !g.idle })
	if d := math.Abs(g.orb.az - want.az); d > 1e-9 {
		t.Fatalf("the camera was taken %.3f rad from the shader's pose", d)
	}
	for k, v := range g.scene.Prop("uniforms").(map[string]float64) {
		moves := strings.HasPrefix(k, "u_bv") || strings.HasPrefix(k, "u_bb") || strings.HasPrefix(k, "u_bc")
		if moves && v != 0 {
			t.Errorf("%s = %v after take, want 0", k, v)
		}
	}
}

func TestIdleInput(t *testing.T) {
	g, queue, clock := idleCity(t)
	g.startIdle()
	clock.at = 10
	goal, _ := g.legB.at(10)

	g.onZoom(0, 0, 100)
	if g.tgt.dist != g.orb.dist {
		t.Fatal("the zoom moved the camera before it was taken")
	}
	until(t, queue, "the camera was never taken", func() bool { return !g.idle })
	if g.tgt.dist <= goal.dist {
		t.Fatal("the zoom was dropped")
	}
}

func TestAtClock(t *testing.T) {
	g, queue, clock := idleCity(t)
	g.idle = true
	sent := false
	g.atClock(0.4, func(_, _ float64) { sent = true })

	deadline := time.After(400 * time.Millisecond)
	for waiting := true; waiting; {
		select {
		case fn := <-queue:
			fn()
		case <-deadline:
			waiting = false
		}
	}
	if sent {
		t.Fatal("the next leg was sent before the scene clock moved")
	}
	clock.at = 0.2
	until(t, queue, "the next leg was never sent", func() bool { return sent })
}

func TestWindBack(t *testing.T) {
	g, _, clock := idleCity(t)
	g.startIdle()
	const due = 900.0
	_, want := g.legAt(due)

	g.dwellOver(due-legLead.Seconds(), due)
	if want := 1 - legLead.Seconds(); math.Abs(clock.at-want) > 1e-9 {
		t.Fatalf("scene clock set to %.2f, want %.2f", clock.at, want)
	}
	if at := g.scene.Prop("uniforms").(map[string]float64)["u_bt"]; at != 1 {
		t.Fatalf("the next leg starts at %.2f, want 1", at)
	}
	_, got := g.legAt(clock.at + legLead.Seconds())
	if d := math.Abs(wrapAngle(got.az - want.az)); d > 1e-6 {
		t.Fatalf("winding the clock back moved the camera %.4f rad", d)
	}
}

func TestHiddenWindow(t *testing.T) {
	g, queue, _ := idleCity(t)
	g.startIdle()

	g.setVisible(false)
	if u := g.scene.Prop("uniforms").(map[string]float64); u["u_rate"] != 0 {
		t.Fatal("the idle camera keeps running in a window nobody can see")
	}
	until(t, queue, "the hidden camera was never taken", func() bool { return !g.idle })

	g.lastAct = time.Now().Add(-time.Minute)
	g.setVisible(true)
	until(t, queue, "the idle camera did not come back with the window", func() bool { return g.idle })
}

func TestGlide(t *testing.T) {
	const goal, speed = 5.0, 3.0
	settle := glide{tgt: 1, orb: 0.4}
	settle.ease(goal, lagOf(turnStep))
	follow := glide{tgt: 1, orb: 0.4}
	follow.chase(1, speed, lagOf(chaseStep))

	dt := stepEvery.Seconds()
	sTgt, sOrb, fTgt, fOrb, point := 1.0, 0.4, 1.0, 0.4, 1.0
	for i := 1; i <= 125; i++ {
		sWas, fWas := sOrb, fOrb
		sTgt += (goal - sTgt) * turnStep
		sOrb += (sTgt - sOrb) * lensStep
		point += speed * dt
		fTgt += (point - fTgt) * chaseStep
		fOrb += (fTgt - fOrb) * lensStep

		at := float64(i) * dt
		if _, got := settle.at(at); math.Abs(got-sOrb) > math.Abs(sOrb-sWas)+0.005 {
			t.Fatalf("easing to a goal: %.3f at %.2fs, the stepped camera is at %.3f", got, at, sOrb)
		}
		if _, got := follow.at(at); math.Abs(got-fOrb) > math.Abs(fOrb-fWas)+0.005 {
			t.Fatalf("chasing a point: %.3f at %.2fs, the stepped camera is at %.3f", got, at, fOrb)
		}
	}
}
