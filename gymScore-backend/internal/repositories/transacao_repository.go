package repositories

import (
	"errors"
	"time"

	"gymScore-backend/internal/models"

	"gorm.io/gorm"
)

// TransacaoRepository consulta e cria linhas do ledger que NÃO movimentam saldo
// (a movimentação em si é sempre feita pelo CarteiraRepository).
type TransacaoRepository interface {
	// CriarDepositoPendente grava o depósito PIX pendente (sem tocar no saldo).
	CriarDepositoPendente(t *models.Transacao) error
	// BuscarDepositoDoUsuario devolve nil se o depósito não existir OU não for do usuário.
	BuscarDepositoDoUsuario(asaasID string, idUsuario uint) (*models.Transacao, error)
	// BuscarDeposito busca pelo ID do Asaas (uso interno: webhook).
	BuscarDeposito(asaasID string) (*models.Transacao, error)
	ListarPorUsuario(idUsuario uint) ([]models.Transacao, error)
	// VincularCobranca grava o ID da cobrança do Asaas no depósito pendente criado antes da cobrança.
	VincularCobranca(id uint, asaasPaymentID string) error
	// FalharDeposito marca como failed um depósito pending (cobrança não criada). Não mexe em saldo.
	FalharDeposito(id uint) error
	// BuscarDepositoPendenteRecente devolve o depósito pending COM cobrança, do usuário, do mesmo valor,
	// criado depois de `desde` (mais novo primeiro); nil se não houver.
	BuscarDepositoPendenteRecente(idUsuario uint, valorCentavos int64, desde time.Time) (*models.Transacao, error)
}

type transacaoRepository struct {
	db *gorm.DB
}

func NovoTransacaoRepository(db *gorm.DB) TransacaoRepository {
	return &transacaoRepository{db}
}

func (r *transacaoRepository) CriarDepositoPendente(t *models.Transacao) error {
	t.Tipo = models.TipoDeposito
	t.Status = models.TransacaoPending
	return r.db.Create(t).Error
}

func (r *transacaoRepository) BuscarDepositoDoUsuario(asaasID string, idUsuario uint) (*models.Transacao, error) {
	var t models.Transacao
	err := r.db.Where("asaas_payment_id = ? AND id_usuario = ? AND tipo = ?", asaasID, idUsuario, models.TipoDeposito).
		First(&t).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &t, err
}

func (r *transacaoRepository) BuscarDeposito(asaasID string) (*models.Transacao, error) {
	var t models.Transacao
	err := r.db.Where("asaas_payment_id = ? AND tipo = ?", asaasID, models.TipoDeposito).First(&t).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &t, err
}

// ListarPorUsuario retorna todas as transações de um usuário ordenadas pela mais recente
func (r *transacaoRepository) ListarPorUsuario(idUsuario uint) ([]models.Transacao, error) {
	var lista []models.Transacao
	return lista, r.db.Where("id_usuario = ?", idUsuario).Order("created_at DESC").Find(&lista).Error
}

func (r *transacaoRepository) VincularCobranca(id uint, asaasPaymentID string) error {
	return r.db.Model(&models.Transacao{}).
		Where("id = ? AND tipo = ? AND asaas_payment_id IS NULL", id, models.TipoDeposito).
		Update("asaas_payment_id", asaasPaymentID).Error
}

func (r *transacaoRepository) FalharDeposito(id uint) error {
	return r.db.Model(&models.Transacao{}).
		Where("id = ? AND tipo = ? AND status = ?", id, models.TipoDeposito, models.TransacaoPending).
		Update("status", models.TransacaoFailed).Error
}

func (r *transacaoRepository) BuscarDepositoPendenteRecente(idUsuario uint, valorCentavos int64, desde time.Time) (*models.Transacao, error) {
	var t models.Transacao
	err := r.db.Where("id_usuario = ? AND tipo = ? AND status = ? AND valor_centavos = ? AND asaas_payment_id IS NOT NULL AND created_at >= ?",
		idUsuario, models.TipoDeposito, models.TransacaoPending, valorCentavos, desde).
		Order("created_at DESC").First(&t).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &t, err
}
