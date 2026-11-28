package monitor

import "testing"

func TestStateMachine(t *testing.T) {
	s := State{Status: StatusPendente}
	s = Next(s, true, 10, 100)
	if s.Status != StatusPendente {
		t.Fatal("um sucesso não deve confirmar online")
	}
	s = Next(s, true, 10, 100)
	if s.Status != StatusOnline {
		t.Fatal("dois sucessos confirmam online")
	}
	s = Next(Next(s, false, 0, 100), false, 0, 100)
	if s.Status != StatusOnline {
		t.Fatal("duas falhas ainda não derrubam")
	}
	s = Next(s, false, 0, 100)
	if s.Status != StatusOffline {
		t.Fatal("três falhas derrubam")
	}
	s = Next(s, true, 10, 100)
	if s.Status != StatusOffline {
		t.Fatal("um sucesso não recupera")
	}
	s = Next(s, true, 10, 100)
	if s.Status != StatusOnline {
		t.Fatal("dois sucessos recuperam")
	}
	for i := 0; i < 3; i++ {
		s = Next(s, true, 500, 100)
	}
	if !s.Degraded {
		t.Fatal("três latências altas degradam")
	}
	s = Next(Next(s, true, 10, 100), true, 10, 100)
	if s.Degraded {
		t.Fatal("duas normais limpam")
	}
}

func TestValidTarget(t *testing.T) {
	for _, ok := range []string{"10.0.0.1", "olt-bage.newlife", "router1"} {
		if !ValidTarget(ok) {
			t.Error(ok)
		}
	}
	for _, bad := range []string{"", "http://x", "1.1.1.1:80", "a b"} {
		if ValidTarget(bad) {
			t.Error(bad)
		}
	}
}

func TestCrypto(t *testing.T) {
	a := &App{Key: "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff"}
	enc, err := a.encrypt("segredo", 7)
	if err != nil {
		t.Fatal(err)
	}
	if p, err := a.decrypt(enc, 7); err != nil || p != "segredo" {
		t.Fatal(p, err)
	}
	if _, err := a.decrypt(enc, 8); err == nil {
		t.Fatal("senha de outro equipamento não pode abrir")
	}
}
