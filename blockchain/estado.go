package blockchain

import (
	"fmt"
	"sync"
)

// ContaUsuario representa o estado financeiro e reputacional calculado de um participante.
type ContaUsuario struct {
	ChavePublica    string  `json:"chave_publica"`
	SaldoDisponivel float64 `json:"saldo_disponivel"`
	SaldoBloqueado  float64 `json:"saldo_bloqueado"` // Tokens comprometidos em reservas (Escrow)
	SomaNotas       int     `json:"soma_notas"`
	TotalAvaliacoes int     `json:"total_avaliacoes"`
}

// MediaReputacao retorna a nota média do usuário (ou 5.0 como padrão inicial).
func (c ContaUsuario) MediaReputacao() float64 {
	if c.TotalAvaliacoes == 0 {
		return 5.0
	}
	return float64(c.SomaNotas) / float64(c.TotalAvaliacoes)
}

// EstadoConsorcio consolida a visão atual do Ledger (saldos, escrows ativos e reputações).
type EstadoConsorcio struct {
	Contas           map[string]*ContaUsuario // ChavePublica -> ContaUsuario
	EscrowsAtivos    map[string]float64       // ReferenciaID (Itinerario) -> Valor retido restante
	AvaliacoesFeitas map[string]bool          // "ReferenciaID:Remetente:Destinatario" -> Evita avaliação duplicada
}

func novoEstadoConsorcio() *EstadoConsorcio {
	return &EstadoConsorcio{
		Contas:           make(map[string]*ContaUsuario),
		EscrowsAtivos:    make(map[string]float64),
		AvaliacoesFeitas: make(map[string]bool),
	}
}

func (e *EstadoConsorcio) obterOuCriarConta(chavePub string) *ContaUsuario {
	if conta, existe := e.Contas[chavePub]; existe {
		return conta
	}
	nova := &ContaUsuario{ChavePublica: chavePub}
	e.Contas[chavePub] = nova
	return nova
}

// aplicarTransacaoNoEstado executa a regra de negócio determinística (Smart Contract nativo)
// sobre o estado em memória, rejeitando qualquer operação inválida ou gasto duplo.
func (e *EstadoConsorcio) aplicarTransacaoNoEstado(tx Transacao) error {
	switch tx.Tipo {

	case TxRecarga:
		if tx.Valor <= 0 {
			return fmt.Errorf("valor de recarga deve ser positivo")
		}
		dest := e.obterOuCriarConta(tx.Destinatario)
		dest.SaldoDisponivel += tx.Valor

	case TxReservaEscrow:
		if tx.Valor <= 0 || tx.ReferenciaID == "" {
			return fmt.Errorf("reserva escrow exige valor positivo e referencia_id")
		}
		rem := e.obterOuCriarConta(tx.Remetente)
		// Prevenção de Gasto Duplo: verifica se há saldo livre suficiente
		if rem.SaldoDisponivel < tx.Valor {
			return fmt.Errorf("saldo insuficiente para reserva: disponível %.2f, exigido %.2f", rem.SaldoDisponivel, tx.Valor)
		}
		rem.SaldoDisponivel -= tx.Valor
		rem.SaldoBloqueado += tx.Valor
		e.EscrowsAtivos[tx.ReferenciaID] += tx.Valor

	case TxLiberarPagamento:
		// Usado tanto para o split de pagamento aos motoristas na conclusão da viagem
		// quanto para repasse de multa em cancelamentos tardios.
		if tx.Valor <= 0 || tx.ReferenciaID == "" {
			return fmt.Errorf("liberação de pagamento exige valor positivo e referencia_id")
		}
		rem := e.obterOuCriarConta(tx.Remetente)
		dest := e.obterOuCriarConta(tx.Destinatario)

		if e.EscrowsAtivos[tx.ReferenciaID] < tx.Valor || rem.SaldoBloqueado < tx.Valor {
			return fmt.Errorf("saldo em escrow insuficiente na referência %s", tx.ReferenciaID)
		}
		rem.SaldoBloqueado -= tx.Valor
		e.EscrowsAtivos[tx.ReferenciaID] -= tx.Valor
		dest.SaldoDisponivel += tx.Valor

	case TxCancelamento:
		// Estorna o valor retido no escrow de volta para o saldo disponível do passageiro.
		if tx.Valor <= 0 || tx.ReferenciaID == "" {
			return fmt.Errorf("cancelamento exige valor positivo e referencia_id")
		}
		rem := e.obterOuCriarConta(tx.Remetente)
		if e.EscrowsAtivos[tx.ReferenciaID] < tx.Valor || rem.SaldoBloqueado < tx.Valor {
			return fmt.Errorf("valor de estorno excede o escrow ativo na referência %s", tx.ReferenciaID)
		}
		rem.SaldoBloqueado -= tx.Valor
		e.EscrowsAtivos[tx.ReferenciaID] -= tx.Valor
		rem.SaldoDisponivel += tx.Valor

	case TxAvaliacao:
		if tx.Nota < 1 || tx.Nota > 5 {
			return fmt.Errorf("nota deve estar entre 1 e 5")
		}
		chaveUnica := fmt.Sprintf("%s:%s:%s", tx.ReferenciaID, tx.Remetente, tx.Destinatario)
		if e.AvaliacoesFeitas[chaveUnica] {
			return fmt.Errorf("avaliação duplicada para esta viagem e usuário")
		}
		dest := e.obterOuCriarConta(tx.Destinatario)
		dest.SomaNotas += tx.Nota
		dest.TotalAvaliacoes++
		e.AvaliacoesFeitas[chaveUnica] = true

	default:
		return fmt.Errorf("tipo de transação desconhecido: %s", tx.Tipo)
	}

	return nil
}

// CalcularEstadoAtual reconstrói todas as contas e saldos percorrendo a cadeia desde o Bloco 0.
func (bc *Blockchain) CalcularEstadoAtual() (*EstadoConsorcio, error) {
	blocos := bc.ObterTodosBlocos()
	estado := novoEstadoConsorcio()

	for _, bloco := range blocos {
		for _, tx := range bloco.Transacoes {
			if err := estado.aplicarTransacaoNoEstado(tx); err != nil {
				return nil, fmt.Errorf("inconsistência no bloco %d (tx %s): %w", bloco.Indice, tx.ID, err)
			}
		}
	}
	return estado, nil
}

// ValidarTransacoesParaNovoBloco simula a aplicação de um lote de transações propostas
// sobre o estado atual da cadeia. Usado pelos nós validadores antes de assinarem um bloco.
func (bc *Blockchain) ValidarTransacoesParaNovoBloco(transacoes []Transacao) error {
	estadoSimulado, err := bc.CalcularEstadoAtual()
	if err != nil {
		return err
	}

	for _, tx := range transacoes {
		if !VerificarAssinaturaTransacao(tx) {
			return fmt.Errorf("assinatura Ed25519 inválida na transação %s", tx.ID)
		}
		if err := estadoSimulado.aplicarTransacaoNoEstado(tx); err != nil {
			return fmt.Errorf("regra de negócio violada na transação %s: %w", tx.ID, err)
		}
	}
	return nil
}

// ConsultarContaUsuario é um atalho de auditoria para consultar saldo e reputação de qualquer usuário.
func (bc *Blockchain) ConsultarContaUsuario(chavePublica string) (ContaUsuario, error) {
	estado, err := bc.CalcularEstadoAtual()
	if err != nil {
		return ContaUsuario{}, err
	}
	return *estado.obterOuCriarConta(chavePublica), nil
}

// GerenciadorConsenso encapsula a criação de blocos e a coleta de assinaturas locais.
type GerenciadorConsenso struct {
	mu             sync.Mutex
	EmpresaID      string
	ChavePrivada   string
	ChavesEmpresas map[string]string // ID_Empresa -> ChavePublica
	QuorumMinimo   int
	Cadeia         *Blockchain
}