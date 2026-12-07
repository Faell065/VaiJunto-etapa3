package blockchain

import (
	"fmt"
	"math"
	"sync"
)

// ContaUsuario representa o estado financeiro e reputacional calculado de um participante.
type ContaUsuario struct {
	ChavePublica    string         `json:"chave_publica"`
	SaldoDisponivel float64        `json:"saldo_disponivel"`
	SaldoBloqueado  float64        `json:"saldo_bloqueado"` // Tokens comprometidos em reservas (Escrow)
	SomaNotas       int            `json:"soma_notas"`
	TotalAvaliacoes int            `json:"total_avaliacoes"`
	Ocorrencias     map[string]int `json:"ocorrencias,omitempty"`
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
	Contas                map[string]*ContaUsuario // ChavePublica -> ContaUsuario
	EscrowsAtivos         map[string]EscrowAtivo   // ReferenciaID -> proprietário e valor retido restante
	AvaliacoesFeitas      map[string]bool          // "ReferenciaID:Remetente:Destinatario" -> Evita avaliação duplicada
	TransacoesFeitas      map[string]bool          // IDs globais de transação, para rejeitar replay
	ViagensFinalizadas    map[string]bool          // Referências cujo escrow foi totalmente liquidado
	OcorrenciasFeitas     map[string]bool
	IdentidadesVinculadas map[string]string // chave nova -> identidade pública original
}

type EscrowAtivo struct {
	Pagador           string           `json:"pagador"`
	Valor             float64          `json:"valor"`
	Participantes     map[string]bool  `json:"participantes"`
	PartidasMotorista map[string]int64 `json:"partidas_motorista"`
}

// ConsultarEscrow retorna os participantes e horários imutáveis registrados na reserva.
func (bc *Blockchain) ConsultarEscrow(referencia string) (EscrowAtivo, error) {
	estado, err := bc.CalcularEstadoAtual()
	if err != nil {
		return EscrowAtivo{}, err
	}
	escrow, ok := estado.EscrowsAtivos[referencia]
	if !ok {
		return EscrowAtivo{}, fmt.Errorf("escrow não encontrado para %s", referencia)
	}
	return escrow, nil
}

func novoEstadoConsorcio() *EstadoConsorcio {
	return &EstadoConsorcio{
		Contas:                make(map[string]*ContaUsuario),
		EscrowsAtivos:         make(map[string]EscrowAtivo),
		AvaliacoesFeitas:      make(map[string]bool),
		TransacoesFeitas:      make(map[string]bool),
		ViagensFinalizadas:    make(map[string]bool),
		OcorrenciasFeitas:     make(map[string]bool),
		IdentidadesVinculadas: make(map[string]string),
	}
}

func (e *EstadoConsorcio) obterOuCriarConta(chavePub string) *ContaUsuario {
	if conta, existe := e.Contas[chavePub]; existe {
		return conta
	}
	nova := &ContaUsuario{ChavePublica: chavePub, Ocorrencias: make(map[string]int)}
	e.Contas[chavePub] = nova
	return nova
}

func (e *EstadoConsorcio) identidadeRaiz(chave string) string {
	visitadas := make(map[string]bool)
	for e.IdentidadesVinculadas[chave] != "" && !visitadas[chave] {
		visitadas[chave] = true
		chave = e.IdentidadesVinculadas[chave]
	}
	return chave
}

func (e *EstadoConsorcio) participanteDoEscrow(escrow EscrowAtivo, chave string) bool {
	raiz := e.identidadeRaiz(chave)
	for participante := range escrow.Participantes {
		if e.identidadeRaiz(participante) == raiz {
			return true
		}
	}
	return false
}

// aplicarTransacaoNoEstado executa a regra de negócio determinística (Smart Contract nativo)
// sobre o estado em memória, rejeitando qualquer operação inválida ou gasto duplo.
func (e *EstadoConsorcio) aplicarTransacaoNoEstado(tx Transacao) (err error) {
	if tx.ID == "" || e.TransacoesFeitas[tx.ID] {
		return fmt.Errorf("ID de transação ausente ou repetido: %s", tx.ID)
	}
	defer func() {
		if err == nil {
			e.TransacoesFeitas[tx.ID] = true
		}
	}()
	switch tx.Tipo {

	case TxRecarga:
		if tx.Valor <= 0 {
			return fmt.Errorf("valor de recarga deve ser positivo")
		}
		dest := e.obterOuCriarConta(tx.Destinatario)
		dest.SaldoDisponivel += tx.Valor

	case TxReservaEscrow:
		if tx.Valor <= 0 || tx.ReferenciaID == "" || len(tx.Participantes) < 2 || len(tx.PartidasMotorista) == 0 {
			return fmt.Errorf("reserva escrow exige valor positivo e referencia_id")
		}
		if _, existe := e.EscrowsAtivos[tx.ReferenciaID]; existe {
			return fmt.Errorf("já existe escrow para a referência %s", tx.ReferenciaID)
		}
		participantes := make(map[string]bool, len(tx.Participantes))
		for _, participante := range tx.Participantes {
			participantes[participante] = true
		}
		if !participantes[tx.Remetente] {
			return fmt.Errorf("passageiro não pertence ao escrow")
		}
		partidas := make(map[string]int64, len(tx.PartidasMotorista))
		for motorista, partida := range tx.PartidasMotorista {
			if !participantes[motorista] || partida <= 0 {
				return fmt.Errorf("horário de partida ou motorista inválido no escrow")
			}
			partidas[motorista] = partida
		}
		rem := e.obterOuCriarConta(tx.Remetente)
		// Prevenção de Gasto Duplo: verifica se há saldo livre suficiente
		if rem.SaldoDisponivel < tx.Valor {
			return fmt.Errorf("saldo insuficiente para reserva: disponível %.2f, exigido %.2f", rem.SaldoDisponivel, tx.Valor)
		}
		rem.SaldoDisponivel -= tx.Valor
		rem.SaldoBloqueado += tx.Valor
		e.EscrowsAtivos[tx.ReferenciaID] = EscrowAtivo{Pagador: tx.Remetente, Valor: tx.Valor, Participantes: participantes, PartidasMotorista: partidas}

	case TxLiberarPagamento:
		// Usado tanto para o split de pagamento aos motoristas na conclusão da viagem
		// quanto para repasse de multa em cancelamentos tardios.
		if tx.Valor <= 0 || tx.ReferenciaID == "" {
			return fmt.Errorf("liberação de pagamento exige valor positivo e referencia_id")
		}
		rem := e.obterOuCriarConta(tx.Remetente)
		dest := e.obterOuCriarConta(tx.Destinatario)

		escrow, existe := e.EscrowsAtivos[tx.ReferenciaID]
		if !existe || escrow.Pagador != tx.Remetente || !e.participanteDoEscrow(escrow, tx.Destinatario) || escrow.Valor < tx.Valor || rem.SaldoBloqueado < tx.Valor {
			return fmt.Errorf("saldo em escrow insuficiente na referência %s", tx.ReferenciaID)
		}
		rem.SaldoBloqueado -= tx.Valor
		escrow.Valor -= tx.Valor
		e.EscrowsAtivos[tx.ReferenciaID] = escrow
		dest.SaldoDisponivel += tx.Valor
		if escrow.Valor == 0 {
			e.ViagensFinalizadas[tx.ReferenciaID] = true
		}

	case TxCancelamento:
		// Estorna o valor retido no escrow de volta para o saldo disponível do passageiro.
		if tx.Valor <= 0 || tx.ReferenciaID == "" {
			return fmt.Errorf("cancelamento exige valor positivo e referencia_id")
		}
		rem := e.obterOuCriarConta(tx.Remetente)
		escrow, existe := e.EscrowsAtivos[tx.ReferenciaID]
		if !existe || escrow.Pagador != tx.Remetente || tx.Destinatario != tx.Remetente || escrow.Valor < tx.Valor || rem.SaldoBloqueado < tx.Valor {
			return fmt.Errorf("valor de estorno excede o escrow ativo na referência %s", tx.ReferenciaID)
		}
		rem.SaldoBloqueado -= tx.Valor
		escrow.Valor -= tx.Valor
		e.EscrowsAtivos[tx.ReferenciaID] = escrow
		rem.SaldoDisponivel += tx.Valor
		if escrow.Valor == 0 {
			e.ViagensFinalizadas[tx.ReferenciaID] = true
		}

	case TxAvaliacao:
		escrow := e.EscrowsAtivos[tx.ReferenciaID]
		if tx.Nota < 1 || tx.Nota > 5 || !e.ViagensFinalizadas[tx.ReferenciaID] || !e.participanteDoEscrow(escrow, tx.Remetente) || !e.participanteDoEscrow(escrow, tx.Destinatario) || e.identidadeRaiz(tx.Remetente) == e.identidadeRaiz(tx.Destinatario) {
			return fmt.Errorf("nota deve estar entre 1 e 5")
		}
		chaveUnica := fmt.Sprintf("%s:%s:%s", tx.ReferenciaID, tx.Remetente, tx.Destinatario)
		if e.AvaliacoesFeitas[chaveUnica] {
			return fmt.Errorf("avaliação duplicada para esta viagem e usuário")
		}
		dest := e.obterOuCriarConta(e.identidadeRaiz(tx.Destinatario))
		dest.SomaNotas += tx.Nota
		dest.TotalAvaliacoes++
		e.AvaliacoesFeitas[chaveUnica] = true

	case TxOcorrencia:
		if tx.Evento != "AUSENCIA" && tx.Evento != "DENUNCIA" && tx.Evento != "CANCELAMENTO_TARDIO" || tx.Valor != 0 || tx.Nota != 0 {
			return fmt.Errorf("tipo de ocorrência inválido")
		}
		if tx.ReferenciaID == "" || tx.Remetente == tx.Destinatario {
			return fmt.Errorf("ocorrência exige referência e dois participantes distintos")
		}
		escrow, existe := e.EscrowsAtivos[tx.ReferenciaID]
		if !existe || !e.participanteDoEscrow(escrow, tx.Remetente) || !e.participanteDoEscrow(escrow, tx.Destinatario) {
			return fmt.Errorf("ocorrência não vinculada a reserva do ledger")
		}
		switch tx.Evento {
		case "DENUNCIA", "CANCELAMENTO_TARDIO":
			if !e.ViagensFinalizadas[tx.ReferenciaID] {
				return fmt.Errorf("evento exige reserva concluída ou cancelada")
			}
		case "AUSENCIA":
			motorista := tx.Remetente
			if tx.Remetente == escrow.Pagador {
				motorista = tx.Destinatario
			}
			partida, existe := escrow.PartidasMotorista[e.identidadeRaiz(motorista)]
			if !existe {
				partida, existe = escrow.PartidasMotorista[motorista]
			}
			if !existe || tx.Timestamp < partida || !((tx.Remetente == escrow.Pagador && e.participanteDoEscrow(escrow, tx.Destinatario)) || (tx.Destinatario == escrow.Pagador && existe)) {
				return fmt.Errorf("ausência sem vínculo de passageiro/motorista após o embarque")
			}
		}
		chaveUnica := fmt.Sprintf("%s:%s:%s:%s", tx.ReferenciaID, tx.Remetente, tx.Destinatario, tx.Evento)
		if e.OcorrenciasFeitas[chaveUnica] {
			return fmt.Errorf("ocorrência duplicada para esta viagem")
		}
		dest := e.obterOuCriarConta(e.identidadeRaiz(tx.Destinatario))
		if dest.Ocorrencias == nil {
			dest.Ocorrencias = make(map[string]int)
		}
		dest.Ocorrencias[tx.Evento]++
		e.OcorrenciasFeitas[chaveUnica] = true

	case TxMigracaoIdentidade:
		if tx.Remetente == tx.Destinatario || tx.ReferenciaID == "" || tx.Valor != 0 || tx.Nota != 0 {
			return fmt.Errorf("migração de identidade inválida")
		}
		raizAntiga, raizNova := e.identidadeRaiz(tx.Remetente), e.identidadeRaiz(tx.Destinatario)
		if raizAntiga == raizNova || raizNova != tx.Destinatario {
			return fmt.Errorf("chave de destino já vinculada a outra identidade")
		}
		e.IdentidadesVinculadas[tx.Destinatario] = raizAntiga
		e.obterOuCriarConta(raizAntiga)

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
			if err := bc.validarEmissorTransacao(tx); err != nil {
				return nil, fmt.Errorf("inconsistência no bloco %d (tx %s): %w", bloco.Indice, tx.ID, err)
			}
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
		if !ChavePublicaValida(tx.Destinatario) {
			return fmt.Errorf("destinatário inválido na transação %s", tx.ID)
		}
		if err := bc.validarEmissorTransacao(tx); err != nil {
			return fmt.Errorf("transação %s: %w", tx.ID, err)
		}
		if math.IsNaN(tx.Valor) || math.IsInf(tx.Valor, 0) {
			return fmt.Errorf("valor inválido na transação %s", tx.ID)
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
	conta := *estado.obterOuCriarConta(chavePublica)
	reputacao := estado.obterOuCriarConta(estado.identidadeRaiz(chavePublica))
	conta.SomaNotas = reputacao.SomaNotas
	conta.TotalAvaliacoes = reputacao.TotalAvaliacoes
	conta.Ocorrencias = make(map[string]int, len(reputacao.Ocorrencias))
	for evento, total := range reputacao.Ocorrencias {
		conta.Ocorrencias[evento] = total
	}
	return conta, nil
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
