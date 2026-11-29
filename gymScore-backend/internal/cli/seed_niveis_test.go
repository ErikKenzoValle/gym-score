package cli

import (
	"testing"

	"gymScore-backend/internal/repositories"
	"gymScore-backend/internal/services"
)

// Cada perfil de nível, com as contagens que o seed grava, cai exatamente no nível alvo.
func TestPerfisNivelSeed_NivelAlvo(t *testing.T) {
	if len(perfisNivelSeed) != 10 {
		t.Fatalf("esperava 10 perfis, veio %d", len(perfisNivelSeed))
	}
	for _, pf := range perfisNivelSeed {
		c := repositories.ComponentesGymScore{Primeiros: pf.Primeiros, Segundos: pf.Segundos, Terceiros: pf.Terceiros,
			OutrosPremiados: pf.Outros, Presencas: pf.Presencas, DiasTreino: pf.DiasTreino}
		p := services.PontuacaoGymScore(c)
		if p != pf.Pontos || services.NivelPorPontuacao(p) != pf.Nivel {
			t.Errorf("%s: pontos %d (alvo %d), nível %d (alvo %d)", pf.Email, p, pf.Pontos, services.NivelPorPontuacao(p), pf.Nivel)
		}
	}
}

// O pool de desafios entrega exatamente as contagens de cada perfil, sem repetir pessoa ou posição.
func TestPoolDesafiosNivelSeed_BateComPerfis(t *testing.T) {
	pool, err := poolDesafiosNivelSeed()
	if err != nil {
		t.Fatal(err)
	}
	if len(pool) < 25 {
		t.Fatalf("pool com %d desafios (< 25)", len(pool))
	}
	got := map[string]*repositories.ComponentesGymScore{}
	for _, pf := range perfisNivelSeed {
		got[pf.Email] = &repositories.ComponentesGymScore{}
	}
	for _, h := range pool {
		vistos := map[string]bool{}
		for i, quem := range h.podio {
			if vistos[quem] {
				t.Fatalf("%s repetido em %q", quem, h.titulo)
			}
			vistos[quem] = true
			c := got[quem]
			c.Presencas++
			switch i + 1 {
			case 1:
				c.Primeiros++
			case 2:
				c.Segundos++
			case 3:
				c.Terceiros++
			default:
				c.OutrosPremiados++
			}
		}
		for _, quem := range h.extras {
			if vistos[quem] {
				t.Fatalf("%s repetido em %q", quem, h.titulo)
			}
			vistos[quem] = true
			got[quem].Presencas++
		}
		if h.diasAtras < 1 || h.diasAtras > 1095 {
			t.Errorf("%q: dias atrás %d fora de 3 anos", h.titulo, h.diasAtras)
		}
	}
	for _, pf := range perfisNivelSeed {
		c := got[pf.Email]
		c.DiasTreino = pf.DiasTreino
		p := services.PontuacaoGymScore(*c)
		if p != pf.Pontos || services.NivelPorPontuacao(p) != pf.Nivel {
			t.Errorf("%s: %+v -> %d pontos, nível %d (alvo %d/%d)", pf.Email, *c, p, services.NivelPorPontuacao(p), pf.Pontos, pf.Nivel)
		}
	}
}
