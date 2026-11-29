package cli

import (
	"fmt"
	"sort"
	"time"

	"gymScore-backend/internal/models"
	"gymScore-backend/internal/repositories"
)

// Contas de atleta por Nível GymScore (1 a 10), com histórico realista. Dados em `perfisNivelSeed`;
// a pontuação alvo de cada perfil cai exatamente na faixa do nível (ver teste unitário).
// Idempotente: desafios do pool são reconhecidos pelo título, treinos pelo código (SEEDN01..SEEDN10)
// e o saldo pelo ledger (`ajuste`, uma vez por usuário).

const (
	prefixoDesafioNivelSeed = "Histórico níveis: "
	qtdDesafiosNivelSeed    = 30
	saldoNivelSeedCentavos  = int64(20_000) // R$ 200,00 por conta de nível
)

// perfilNivelSeed descreve um atleta de nível.
type perfilNivelSeed struct {
	Nivel                            int
	Email, Nome, Sobrenome, Username string
	CPFBase, Genero                  string
	DiasTreino, Presencas            int // Presencas inclui as de pódio
	Primeiros, Segundos, Terceiros   int
	Outros                           int // 4º em diante
	Pontos                           int // pontuação alvo (conferida no teste)
	Codigo                           string
	Sessoes                          [][]string // grupos musculares de cada sessão (rodízio)
}

var perfisNivelSeed = []perfilNivelSeed{
	{1, "nivel01@gymscore.test", "Lia", "Novata", "lia_n1", "900000101", "F", 8, 0, 0, 0, 0, 0, 8, "SEEDN01",
		[][]string{{"peito", "costas", "pernas"}, {"ombro", "biceps", "triceps"}}},
	{2, "nivel02@gymscore.test", "Bruno", "Começo", "bruno_n2", "900000102", "M", 25, 1, 0, 0, 0, 0, 35, "SEEDN02",
		[][]string{{"pernas", "pernas", "abdominal"}, {"pernas", "abdominal"}}},
	{3, "nivel03@gymscore.test", "Carla", "Ritmo", "carla_n3", "900000103", "F", 50, 2, 0, 0, 0, 0, 70, "SEEDN03",
		[][]string{{"pernas", "abdominal", "ombro", "costas"}, {"peito", "pernas", "abdominal"}}},
	{4, "nivel04@gymscore.test", "Diego", "Passo", "diego_n4", "900000104", "M", 80, 3, 0, 0, 1, 0, 135, "SEEDN04",
		[][]string{{"pernas", "pernas", "abdominal"}, {"pernas", "costas", "abdominal"}}},
	{5, "nivel05@gymscore.test", "Elisa", "Firme", "elisa_n5", "900000105", "F", 110, 5, 0, 1, 1, 0, 220, "SEEDN05",
		[][]string{{"costas", "costas", "ombro", "abdominal"}, {"peito", "ombro", "costas", "pernas"}}},
	{6, "nivel06@gymscore.test", "Fábio", "Forte", "fabio_n6", "900000106", "M", 150, 7, 1, 1, 1, 0, 330, "SEEDN06",
		[][]string{{"pernas", "pernas", "ombro", "abdominal"}, {"peito", "costas", "triceps", "biceps"}, {"pernas", "ombro", "abdominal"}}},
	{7, "nivel07@gymscore.test", "Gabi", "Veloz", "gabi_n7", "900000107", "F", 200, 10, 2, 1, 1, 0, 460, "SEEDN07",
		[][]string{{"pernas", "pernas", "abdominal"}, {"pernas", "costas", "abdominal"}, {"pernas", "ombro", "abdominal"}}},
	{8, "nivel08@gymscore.test", "Hugo", "Garra", "hugo_n8", "900000108", "M", 260, 14, 3, 2, 2, 0, 670, "SEEDN08",
		[][]string{{"pernas", "pernas", "ombro", "abdominal"}, {"peito", "costas", "triceps", "biceps"}, {"pernas", "ombro", "costas", "abdominal"}}},
	{9, "nivel09@gymscore.test", "Íris", "Elite", "iris_n9", "900000109", "F", 330, 18, 5, 3, 2, 2, 945, "SEEDN09",
		[][]string{{"pernas", "pernas", "abdominal"}, {"pernas", "costas", "abdominal", "ombro"}, {"pernas", "pernas", "peito"}}},
	{10, "nivel10@gymscore.test", "João", "Lenda", "joao_n10", "900000110", "M", 450, 25, 9, 4, 3, 3, 1410, "SEEDN10",
		[][]string{{"pernas", "pernas", "abdominal", "ombro"}, {"peito", "costas", "triceps", "biceps"}, {"pernas", "costas", "peito", "abdominal"},
			{"ombro", "antebraco", "abdominal", "pernas"}}},
}

// categoriasNivelSeed: rodízio de categorias do pool de desafios.
var categoriasNivelSeed = []string{"corrida", "ciclismo", "funcional", "natacao", "crossfit", "musculacao", "calistenia", "luta", "geral"}

// poolDesafiosNivelSeed distribui presenças e pódios dos perfis em qtdDesafiosNivelSeed desafios, de modo
// que cada perfil tenha exatamente as contagens da tabela e ninguém repita posição nem apareça duas
// vezes no mesmo desafio. As chaves de pessoa são os e-mails. Determinístico (sem sorteio).
func poolDesafiosNivelSeed() ([]historicoSeed, error) {
	// a distribuição é uma busca gulosa com ponto de partida deslocado; tenta deslocamentos até fechar
	var ultimo error
	for passo := 0; passo < 500; passo++ {
		pool, err := montarPoolNivelSeed(passo)
		if err == nil {
			return pool, nil
		}
		ultimo = err
	}
	return nil, ultimo
}

func montarPoolNivelSeed(passo int) ([]historicoSeed, error) {
	semente := passo + 1
	pool := make([]historicoSeed, qtdDesafiosNivelSeed)
	presente := make([]map[string]bool, qtdDesafiosNivelSeed)
	for i := range pool {
		cat := categoriasNivelSeed[i%len(categoriasNivelSeed)]
		// do mais antigo (~3 anos) ao mais recente (~10 dias atrás)
		dias := 1050 - i*(1040/(qtdDesafiosNivelSeed-1))
		pool[i] = historicoSeed{titulo: fmt.Sprintf("%s%s #%02d", prefixoDesafioNivelSeed, cat, i+1),
			categoria: cat, diasAtras: dias}
		presente[i] = map[string]bool{}
	}
	// pódios: posição 1..4, em ordem; a posição p só entra onde já existem p-1 colocados (pódio contíguo)
	conta := func(pf perfilNivelSeed, pos int) int {
		return [...]int{0, pf.Primeiros, pf.Segundos, pf.Terceiros, pf.Outros}[pos]
	}
	for pos := 1; pos <= 4; pos++ {
		// intercala as vagas dos perfis (rodízio), para o mesmo atleta não ocupar desafios seguidos
		var fila []string
		for rodada := 0; ; rodada++ {
			achou := false
			for j := len(perfisNivelSeed) - 1; j >= 0; j-- {
				if rodada < conta(perfisNivelSeed[j], pos) {
					fila = append(fila, perfisNivelSeed[j].Email)
					achou = true
				}
			}
			if !achou {
				break
			}
		}
		for _, email := range fila {
			semente = (semente*1103515245 + 12345) & 0x7fffffff
			inicio := 0
			if passo > 0 {
				inicio = semente % len(pool)
			}
			ok := false
			for d := range pool {
				i := (d + inicio) % len(pool)
				if len(pool[i].podio) == pos-1 && !presente[i][email] {
					pool[i].podio = append(pool[i].podio, email)
					presente[i][email] = true
					ok = true
					break
				}
			}
			if !ok {
				return nil, fmt.Errorf("pool de desafios sem lugar para %s na posição %d", email, pos)
			}
		}
	}
	// presenças restantes (sem pódio)
	for _, pf := range perfisNivelSeed {
		falta := pf.Presencas - (pf.Primeiros + pf.Segundos + pf.Terceiros + pf.Outros)
		for i := range pool {
			if falta == 0 {
				break
			}
			if !presente[i][pf.Email] {
				pool[i].extras = append(pool[i].extras, pf.Email)
				presente[i][pf.Email] = true
				falta--
			}
		}
		if falta > 0 {
			return nil, fmt.Errorf("pool de desafios sem presenças suficientes para %s", pf.Email)
		}
	}
	return pool, nil
}

// diasTreinoNivelSeed devolve os deslocamentos (dias atrás, a partir de ontem = 1) dos N dias de treino:
// um a cada 2 dias, para trás (os mais recentes ficam nos últimos 180 dias).
func diasTreinoNivelSeed(n int) []int {
	out := make([]int, n)
	for k := range out {
		out[k] = 1 + 2*k
	}
	return out
}

// niveis cria as contas de nível e devolve os IDs (para o recálculo).
func (s *semeador) niveis(acad *models.Academia, instr *models.Instrutor) ([]uint, error) {
	pessoas := map[string]uint{}
	ids := make([]uint, 0, len(perfisNivelSeed))
	usuarios := map[string]*models.Usuario{}
	for _, pf := range perfisNivelSeed {
		u, err := s.atleta(pf.Email, pf.Nome, pf.Sobrenome, pf.Username, cpfFicticio(pf.CPFBase), pf.Genero,
			fmt.Sprintf("atleta nível %d", pf.Nivel))
		if err != nil {
			return nil, err
		}
		if err := s.creditoSaldo(u.ID, saldoNivelSeedCentavos); err != nil {
			return nil, err
		}
		pessoas[pf.Email] = u.ID
		usuarios[pf.Email] = u
		ids = append(ids, u.ID)
	}
	pool, err := poolDesafiosNivelSeed()
	if err != nil {
		return nil, err
	}
	for _, h := range pool {
		criado, err := s.desafioHistorico(acad, instr, h, pessoas)
		if err != nil {
			return nil, fmt.Errorf("histórico de níveis %q: %w", h.titulo, err)
		}
		if criado {
			s.res.HistoricoCriado++
		}
	}
	for _, pf := range perfisNivelSeed {
		criado, err := s.treinosNivel(pessoas[pf.Email], pf)
		if err != nil {
			return nil, err
		}
		if criado {
			s.res.TreinosCriados++
		}
	}
	return ids, nil
}

// treinosNivel cria (uma vez) o treino do perfil e as conclusões dos N dias distintos.
func (s *semeador) treinosNivel(idUsuario uint, pf perfilNivelSeed) (bool, error) {
	var n int64
	if err := s.tx.Model(&models.Treino{}).Where("codigo = ?", pf.Codigo).Count(&n).Error; err != nil || n > 0 {
		return false, err
	}
	treino := models.Treino{IDUsuario: idUsuario, Nome: fmt.Sprintf("Treino de teste: nível %d", pf.Nivel),
		Descricao: "Criado pelo seed-teste", Codigo: pf.Codigo}
	for i, g := range pf.Sessoes[0] {
		treino.Exercicios = append(treino.Exercicios, models.TreinoExercicio{Nome: "Exercício de " + g,
			GrupoMuscular: g, Ordem: i + 1, Series: 3, Repeticoes: 12})
	}
	if err := s.tx.Create(&treino).Error; err != nil {
		return false, err
	}
	dias := diasTreinoNivelSeed(pf.DiasTreino)
	sort.Sort(sort.Reverse(sort.IntSlice(dias)))
	var conclusoes []models.TreinoConclusao
	for k, d := range dias {
		base := s.agora.AddDate(0, 0, -d)
		quando := time.Date(base.Year(), base.Month(), base.Day(), 18, 30, 0, 0, time.Local)
		for _, g := range pf.Sessoes[k%len(pf.Sessoes)] {
			conclusoes = append(conclusoes, models.TreinoConclusao{IDUsuario: idUsuario, IDTreino: treino.ID,
				GrupoMuscular: g, ConcluidoEm: quando})
		}
	}
	return true, s.tx.CreateInBatches(conclusoes, 200).Error
}

// creditoSaldo credita (uma vez por usuário) o saldo inicial do seed pelo ledger `ajuste`.
func (s *semeador) creditoSaldo(idUsuario uint, centavos int64) error {
	var n int64
	err := s.tx.Model(&models.Transacao{}).
		Where("id_usuario = ? AND tipo = ? AND descricao = ?", idUsuario, models.TipoAjuste, descricaoSaldoSeed).
		Count(&n).Error
	if err != nil || n > 0 {
		return err
	}
	_, err = s.carteira.Creditar(s.tx, repositories.Lancamento{IDUsuario: idUsuario, Tipo: models.TipoAjuste,
		ValorCentavos: centavos, Descricao: descricaoSaldoSeed})
	return err
}

// NiveisAlvoSeed devolve e-mail -> nível alvo das contas de nível (para conferência em testes).
func NiveisAlvoSeed() map[string]int {
	m := make(map[string]int, len(perfisNivelSeed))
	for _, pf := range perfisNivelSeed {
		m[pf.Email] = pf.Nivel
	}
	return m
}
