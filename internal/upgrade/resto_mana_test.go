package upgrade

import "testing"

func TestSpiritRegen(t *testing.T) { // EV-0253
	near(t, "37", spiritRegen(37), 9.25, 1e-9)
	near(t, "50", spiritRegen(50), 12.5, 1e-9)
	near(t, "164", spiritRegen(164), 26.75, 1e-9)
}

func TestWaterRate(t *testing.T) {
	for _, c := range []struct {
		level int
		want  float64
	}{{1, 151.0 / 18}, {14, 437.0 / 21}, {15, 835.0 / 24}, {34, 1344.0 / 27}, {44, 1915.0 / 30}, {60, 2821.0 / 30}} {
		near(t, "water", waterRate(c.level), c.want, 1e-9)
	}
}

func TestInnervateMultipliesMP5(t *testing.T) { // EV-0114
	sh := restoSheet{Level: 40, Spirit: 200, MP5: 50}
	near(t, "innervate", innervateMana(sh, 0.6, 1), 20*(spiritRegen(200)*(5-0.6)+4*50.0/5), 1e-9)
	sh.Level = 39
	near(t, "before 40", innervateMana(sh, 0.6, 1), 0, 0)
}
