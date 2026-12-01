package blockchain

import "sync"

// TipoTransacao define as operações suportadas pelo Ledger do VaiJunto.
type TipoTransacao string

const (
	TxRecarga          TipoTransacao = "RECARGA"           // Depósito de tokens para o passageiro
	TxReservaEscrow    TipoTransacao = "RESERVA_ESCROW"    // Bloqueio de tokens na confirmação da reserva
	TxLiberarPagamento TipoTransacao = "LIBERAR_PAGAMENTO" // Repasse aos motoristas após viagem concluída
	TxCancelamento     TipoTransacao = "CANCELAMENTO"      // Estorno/retenção conforme regras do consórcio
	TxAvaliacao        TipoTransacao = "AVALIACAO"         // Registro imutável de nota ou ocorrência
)

// Transacao representa uma operação atômica assinada por quem a originou.
type Transacao struct {
	ID           string        `json:"id"`
	Tipo         TipoTransacao `json:"tipo"`
	Timestamp    int64         `json:"timestamp"`
	Remetente    string        `json:"remetente"`     // Chave Pública (hex) de quem origina a ação
	Destinatario string        `json:"destinatario"`  // Chave Pública (hex) do alvo (motorista, sistema, etc.)
	Valor        float64       `json:"valor"`         // Quantidade de tokens (0 se for avaliação)
	Nota         int           `json:"nota"`          // Nota de 1 a 5 (usado em AVALIACAO)
	ReferenciaID string        `json:"referencia_id"` // ID do itinerário ou trecho vinculado
	Assinatura   string        `json:"assinatura"`    // Assinatura Ed25519 do Remetente
}

// Bloco representa uma página selada do livro-razão distribuído.
type Bloco struct {
	Indice                 uint64            `json:"indice"`
	Timestamp              int64             `json:"timestamp"`
	Transacoes             []Transacao       `json:"transacoes"`
	HashAnterior           string            `json:"hash_anterior"`
	HashAtual              string            `json:"hash_atual"`
	ProponenteID           string            `json:"proponente_id"`           // Ex: "empresa_a"
	AssinaturasValidadores map[string]string `json:"assinaturas_validadores"` // Mapa: ID_Empresa -> Assinatura Ed25519 sobre HashAtual
}

// Blockchain gerencia a cadeia local de blocos com segurança para acesso concorrente.
type Blockchain struct {
	mu             sync.RWMutex
	Blocos         []Bloco
	CaminhoArquivo string
}