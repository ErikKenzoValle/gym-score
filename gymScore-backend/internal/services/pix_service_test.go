package services_test

import (
	"errors"
	"net/http"
	"testing"
	"time"

	"gymScore-backend/internal/models"
	"gymScore-backend/internal/services"
)

// asaasPixFake implementa só o que o fluxo de geração/QR usa (o resto vem do embed nil).
type asaasPixFake struct {
	services.AsaasGateway
	cobrancas  int
	falhasQR   int // quantas chamadas de QR falham antes de dar certo (-1 = sempre)
	chamadasQR int
	umaVez     int // chamadas a BuscarPixQrCodeUmaVez
}

func (a *asaasPixFake) CriarCobrancaPix(_, _ string, _ int64, _, _ string) (*models.AsaasPaymentResponse, error) {
	a.cobrancas++
	return &models.AsaasPaymentResponse{ID: "pay_" + string(rune('0'+a.cobrancas)), Status: "PENDING"}, nil
}
func (a *asaasPixFake) BuscarPixQrCodeUmaVez(id string) (*models.AsaasPixQrCodeResponse, error) {
	a.umaVez++
	return a.BuscarPixQrCode(id)
}
func (a *asaasPixFake) BuscarPixQrCode(string) (*models.AsaasPixQrCodeResponse, error) {
	a.chamadasQR++
	if a.falhasQR < 0 || a.chamadasQR <= a.falhasQR {
		return nil, errors.New("asaas: QR indisponível")
	}
	return &models.AsaasPixQrCodeResponse{EncodedImage: "img", Payload: "copia-e-cola", ExpirationDate: "2026-12-01"}, nil
}

type transacaoRepoFake struct {
	linhas []*models.Transacao
}

func (r *transacaoRepoFake) CriarDepositoPendente(t *models.Transacao) error {
	t.ID = uint(len(r.linhas) + 1)
	t.Tipo, t.Status, t.CreatedAt = models.TipoDeposito, models.TransacaoPending, time.Now()
	r.linhas = append(r.linhas, t)
	return nil
}
func (r *transacaoRepoFake) BuscarDepositoDoUsuario(asaasID string, uid uint) (*models.Transacao, error) {
	for _, t := range r.linhas {
		if t.AsaasPaymentID != nil && *t.AsaasPaymentID == asaasID && t.IDUsuario == uid {
			return t, nil
		}
	}
	return nil, nil
}
func (r *transacaoRepoFake) BuscarDeposito(string) (*models.Transacao, error)  { return nil, nil }
func (r *transacaoRepoFake) ListarPorUsuario(uint) ([]models.Transacao, error) { return nil, nil }
func (r *transacaoRepoFake) VincularCobranca(id uint, asaasID string) error {
	r.linhas[id-1].AsaasPaymentID = &asaasID
	return nil
}
func (r *transacaoRepoFake) FalharDeposito(id uint) error {
	r.linhas[id-1].Status = models.TransacaoFailed
	return nil
}
func (r *transacaoRepoFake) BuscarDepositoPendenteRecente(uid uint, valor int64, desde time.Time) (*models.Transacao, error) {
	for _, t := range r.linhas {
		if t.IDUsuario == uid && t.ValorCentavos == valor && t.Status == models.TransacaoPending &&
			t.AsaasPaymentID != nil && !t.CreatedAt.Before(desde) {
			return t, nil
		}
	}
	return nil, nil
}

const cpfValidoTeste = "529.982.247-25"

func pixDeTeste(a *asaasPixFake) (services.PIXService, *transacaoRepoFake) {
	usuarios := novoMockUsuarioRepo()
	_ = usuarios.Criar(&models.Usuario{Nome: "Ana", Sobrenome: "Silva"}) // id 1
	_ = usuarios.Criar(&models.Usuario{Nome: "Bia", Sobrenome: "Souza"}) // id 2
	repo := &transacaoRepoFake{}
	return services.NovoPIXService(a, usuarios, repo, nil, services.NotificadorNulo{}), repo
}

func gerar(t *testing.T, s services.PIXService, uid uint) *models.PIXResponse {
	t.Helper()
	r, err := s.GerarPagamento(uid, models.PIXRequest{ValorCentavos: 1000, CPF: cpfValidoTeste})
	if err != nil {
		t.Fatalf("GerarPagamento: %v", err)
	}
	return r
}

func TestGerarPagamento_ComQR(t *testing.T) {
	s, _ := pixDeTeste(&asaasPixFake{})
	r := gerar(t, s, 1)
	if !r.QRDisponivel || r.Payload != "copia-e-cola" || r.QRCodeBase64 != "img" || r.AsaasPaymentID == "" || r.Mensagem != "" {
		t.Fatalf("resposta inesperada: %+v", r)
	}
}

func TestGerarPagamento_QRFalhaSempre_Retorna200ComCobrancaPending(t *testing.T) {
	s, repo := pixDeTeste(&asaasPixFake{falhasQR: -1})
	r := gerar(t, s, 1)
	if r.QRDisponivel || r.Mensagem == "" || r.AsaasPaymentID == "" || r.Payload != "" {
		t.Fatalf("resposta inesperada: %+v", r)
	}
	if len(repo.linhas) != 1 || repo.linhas[0].Status != models.TransacaoPending || repo.linhas[0].AsaasPaymentID == nil {
		t.Fatalf("transação deveria ficar pending e vinculada: %+v", repo.linhas)
	}
}

func TestGerarPagamento_ReaproveitaCobrancaPending(t *testing.T) {
	a := &asaasPixFake{falhasQR: 1} // 1ª geração sem QR, 2ª pedido com QR
	s, repo := pixDeTeste(a)
	r1 := gerar(t, s, 1)
	r2 := gerar(t, s, 1)
	if a.cobrancas != 1 || len(repo.linhas) != 1 {
		t.Fatalf("não deveria duplicar: cobrancas=%d linhas=%d", a.cobrancas, len(repo.linhas))
	}
	if r1.AsaasPaymentID != r2.AsaasPaymentID || r1.QRDisponivel || !r2.QRDisponivel {
		t.Fatalf("r1=%+v r2=%+v", r1, r2)
	}
	// valor diferente ou outro usuário => cobrança nova
	if _, err := s.GerarPagamento(1, models.PIXRequest{ValorCentavos: 2000, CPF: cpfValidoTeste}); err != nil {
		t.Fatal(err)
	}
	gerar(t, s, 2)
	if a.cobrancas != 3 {
		t.Fatalf("esperava 3 cobranças, obteve %d", a.cobrancas)
	}
}

func TestGerarPagamento_NaoReaproveitaCobrancaAntiga(t *testing.T) {
	a := &asaasPixFake{}
	s, repo := pixDeTeste(a)
	gerar(t, s, 1)
	repo.linhas[0].CreatedAt = time.Now().Add(-11 * time.Minute)
	gerar(t, s, 1)
	if a.cobrancas != 2 {
		t.Fatalf("esperava nova cobrança após 10 min, cobrancas=%d", a.cobrancas)
	}
}

func TestBuscarQrCode(t *testing.T) {
	a := &asaasPixFake{falhasQR: 1}
	s, repo := pixDeTeste(a)
	id := gerar(t, s, 1).AsaasPaymentID // QR falhou (1ª chamada)

	// dono + pending + Asaas ok => 200 com QR
	r, err := s.BuscarQrCode(1, id)
	if err != nil || !r.QRDisponivel || r.Payload == "" {
		t.Fatalf("dono: r=%+v err=%v", r, err)
	}
	// não dono => 404
	if _, err := s.BuscarQrCode(2, id); statusPix(err) != http.StatusNotFound {
		t.Fatalf("não dono: %v", err)
	}
	// não pending => 409
	repo.linhas[0].Status = models.TransacaoReceived
	if _, err := s.BuscarQrCode(1, id); statusPix(err) != http.StatusConflict {
		t.Fatalf("não pending: %v", err)
	}
}

func TestBuscarQrCode_AsaasFalha_503ComCodigo(t *testing.T) {
	s, _ := pixDeTeste(&asaasPixFake{falhasQR: -1})
	id := gerar(t, s, 1).AsaasPaymentID
	_, err := s.BuscarQrCode(1, id)
	e, ok := services.AsErroNegocio(err)
	if !ok || e.Status != http.StatusServiceUnavailable || e.Codigo != "qr_indisponivel" {
		t.Fatalf("esperava 503 qr_indisponivel, obteve %v", err)
	}
}

func statusPix(err error) int {
	if e, ok := services.AsErroNegocio(err); ok {
		return e.Status
	}
	return 0
}

// Cobrança reaproveitada: uma única tentativa de QR (sem retry/backoff) e, falhando, qr_disponivel=false.
func TestGerarPagamento_ReaproveitoFazUmaTentativaDeQR(t *testing.T) {
	a := &asaasPixFake{falhasQR: -1}
	s, _ := pixDeTeste(a)
	gerar(t, s, 1) // cria a cobrança (caminho normal: BuscarPixQrCode com retry)
	antes := a.umaVez
	r := gerar(t, s, 1)
	if a.umaVez-antes != 1 || r.QRDisponivel || r.Mensagem == "" || a.cobrancas != 1 {
		t.Fatalf("umaVez=%d r=%+v cobrancas=%d", a.umaVez-antes, r, a.cobrancas)
	}
}
