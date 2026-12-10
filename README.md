# VaiJunto — Consórcio Descentralizado de Caronas com Blockchain

Sistema descentralizado de caronas compartilhadas desenvolvido em **Go** para o **Problema 3 (PBL 3)** da disciplina **TEC502 — Concorrência e Conectividade** (UEFS).

Nesta etapa, o consórcio composto por múltiplas empresas independentes (`empresa_a`, `empresa_b`, `empresa_c`) evolui do modelo transacional distribuído (2PC + REST + TCP do PBL 2) para incorporar um **Ledger Imutável baseado em Blockchain Permissionada de Consórcio**, garantindo **confiança sem autoridade central**, **prevenção de gasto duplo**, **retenção financeira em garantia (*Escrow*)**, **divisão atômica de pagamentos (*Split*)** e **reputação auditável** entre participantes.

---

## Sumário

1. [Conceitos e Características da Blockchain Implementada](#1-conceitos-e-características-da-blockchain-implementada)
2. [Regras de Negócio e Máquina de Estados (Smart Contracts Nativos)](#2-regras-de-negócio-e-máquina-de-estados-smart-contracts-nativos)
3. [Arquitetura e Explicação do Código](#3-arquitetura-e-explicação-do-código)
4. [Comunicação e Protocolos (TCP e API REST)](#4-comunicação-e-protocolos-tcp-e-api-rest)
5. [Pré-requisitos e Instalação](#5-pré-requisitos-e-instalação)
6. [Configuração das Empresas e Chaves Criptográficas](#6-configuração-das-empresas-e-chaves-criptográficas)
7. [Manual de Execução (Docker e Local)](#7-manual-de-execução-docker-e-local)
8. [Manual de Uso do Cliente CLI](#8-manual-de-uso-do-cliente-cli)
9. [Testes Automatizados e Roteiro de Auditoria (Fraude e Falhas)](#9-testes-automatizados-e-roteiro-de-auditoria-fraude-e-falhas)
10. [Limites Conhecidos e Evolução Histórica](#10-limites-conhecidos-e-evolução-histórica)

---

## 1. Conceitos e Características da Blockchain Implementada

A solução foi construída **integralmente em Go utilizando apenas a biblioteca padrão** (`crypto/ed25519`, `crypto/sha256`, `sync`, `encoding/json`, `net/http`), sem dependência de frameworks externos, permitindo controle total sobre criptografia, consenso e persistência.

### Por que uma Blockchain Permissionada de Consórcio?
Diferente de blockchains públicas anônimas (como Bitcoin ou Ethereum), onde qualquer nó pode entrar e exige gasto computacional (*Proof of Work*) para evitar ataques Sybil, no **VaiJunto** os nós validadores são as empresas conhecidas e credenciadas do consórcio. Isso permite:
* **Finalidade Imediata:** Assim que um bloco atinge o quórum de aprovação, ele é selado definitivamente sem risco de bifurcações temporárias (*forks*).
* **Baixa Latência e Eficiência Energética:** Não há mineração por força bruta; o consenso ocorre por votação assinada criptograficamente em milissegundos.

### Os 7 Pilares da Nossa Implementação

| Pilar | Implementação no VaiJunto | Garantia Técnica |
| :--- | :--- | :--- |
| **1. Identidade e Autenticidade (PKI)** | Chaves assimétricas **Ed25519** (`ChavePublica` como endereço de carteira e `ChavePrivada` para assinatura). | Nenhuma transação ou voto de bloco é aceito sem assinatura válida do remetente (não repúdio). |
| **2. Imutabilidade e Encadeamento** | Hashes criptográficos **SHA-256** ligando cada bloco ao anterior (`HashAnterior` $\rightarrow$ `HashAtual`). | Alterar 1 bit em qualquer bloco passado invalida toda a cadeia subsequente. |
| **3. Consenso por Quórum** | Votação distribuída com maioria simples: $\lfloor N / 2 \rfloor + 1$ (com 3 empresas, quórum de **2 votos**). | Tolera a queda/indisponibilidade de até $f = 1$ servidor ($N = 2f + 1$) sem interromper o sistema. |
| **4. Máquina de Estados (*World State*)** | Saldos livres, saldos bloqueados e médias de reputação calculados deterministicamente desde o Bloco #0. | Elimina divergências entre saldo em memória e histórico gravado no disco. |
| **5. Prevenção de Gasto Duplo** | Simulação sequencial de estado (`ValidarTransacoesParaNovoBloco`) antes da aprovação de cada bloco. | Impede que um passageiro comprometa o mesmo saldo em duas reservas simultâneas. |
| **6. Tolerância a Adulteração** | Auditoria local (`ValidarCadeiaCompleta`) + sincronização automática com a cadeia íntegra dos pares. | Se um nó tiver seu arquivo `ledger.json` adulterado manualmente, a fraude é detectada e sobrescrita pela maioria. |
| **7. Bloco Gênesis Determinístico** | Bloco #0 inicializado com `Timestamp` fixo (`1700000000`) e `HashAnterior` zerado. | Todos os nós iniciam com exatamente o mesmo hash raiz (`c5c9caa793d9d6a2...`). |

---

## 2. Regras de Negócio e Máquina de Estados (Smart Contracts Nativos)

As regras econômicas e de governança do consórcio executam de forma determinística em todos os nós validadores antes da assinatura de qualquer bloco:

1. **Recarga de Tokens (`RECARGA`):**
   * A empresa emissora assina uma transação creditando tokens na `ChavePublica` do passageiro, aumentando seu `SaldoDisponivel`.
2. **Reserva com Garantia — *Escrow* (`RESERVA_ESCROW`):**
   * Integrada ao protocolo **Two-Phase Commit (2PC)** de reserva de assentos.
   * Após todos os participantes confirmarem a disponibilidade física das vagas (`PREPARED_ALL`), o servidor coordenador submete a transação de bloqueio financeiro assinada pelo passageiro.
   * O valor total do itinerário é transferido de `SaldoDisponivel` para `SaldoBloqueado` e vinculado ao ID da reserva (`EscrowsAtivos`). Se o saldo for insuficiente ou faltar quórum na blockchain, o 2PC executa `ABORT` e libera os assentos preparados.
3. **Conclusão de Viagem e *Split* Atômico (`LIBERAR_PAGAMENTO`):**
   * Quando o passageiro confirma a conclusão da viagem, o coordenador resolve as chaves públicas de todos os motoristas envolvidos (inclusive de outras empresas via REST) e gera **um único bloco** contendo todas as transações de repasse.
   * Por ser uma operação atômica no nível de bloco, ou todos os motoristas recebem suas respectivas parcelas simultaneamente, ou o estado permanece inalterado.
4. **Política de Cancelamento e Multa (`CANCELAMENTO` + `LIBERAR_PAGAMENTO` + `AVALIACAO`):**
   * **Cancelamento pelo Motorista ou dentro do prazo:** Estorno integral (**100%**) do valor bloqueado de volta ao `SaldoDisponivel` do passageiro.
   * **Cancelamento Tardio pelo Passageiro:** Retenção automática de **20%** de multa (distribuída proporcionalmente aos motoristas dos trechos), estorno de **80%** ao passageiro e registro imutável de ocorrência reputacional (`nota: 1`).
5. **Reputação Imutável (`AVALIACAO`):**
   * Passageiros e motoristas avaliam-se mutuamente com notas de `1` a `5` vinculadas ao identificador da viagem (`ReferenciaID`), impedindo avaliações duplicadas para o mesmo par na mesma corrida.

---

## 3. Arquitetura e Explicação do Código

O projeto é organizado em pacotes modulares com responsabilidades bem definidas:

### Pacote `blockchain/` (Novo no PBL 3)
* **`blockchain/estruturas.go`**: Define os tipos de transações (`RECARGA`, `RESERVA_ESCROW`, `LIBERAR_PAGAMENTO`, `CANCELAMENTO`, `AVALIACAO`), a anatomia do `Bloco` (`Indice`, `Timestamp`, `Transacoes`, `HashAnterior`, `HashAtual`, `ProponenteID`, `AssinaturasValidadores`) e a estrutura concorrente `Blockchain` protegida por `sync.RWMutex`.
* **`blockchain/cripto.go`**: Implementa a geração de chaves `Ed25519` (`GerarParDeChaves`), serialização canônica para assinatura (`SerializarTransacaoParaAssinatura`), assinatura e verificação de transações e blocos, além do cálculo de resumo `SHA-256` (`CalcularHashBloco` isola os campos imutáveis antes do hash para evitar dependência circular com o mapa de assinaturas dos validadores).
* **`blockchain/cadeia.go`**: Gerencia o ciclo de vida do *Ledger* (`ledger.json`), a criação do Bloco Gênesis, cópia profunda (*deep copy*) para isolamento de memória entre goroutines, auditoria completa (`ValidarBloco` e `ValidarCadeiaCompleta`) e substituição segura de cadeia (`SubstituirCadeiaSeValida`).
* **`blockchain/estado.go`**: Implementa a Máquina de Estados (*World State*). Percorre os blocos validados desde o Gênesis para reconstruir `SaldoDisponivel`, `SaldoBloqueado` e `MediaReputacao()` de cada chave pública, além de simular lotes de transações (`ValidarTransacoesParaNovoBloco`) antes do voto.

### Pacotes de Rede, Domínio e Aplicação
* **`servidor/blockchain_consenso.go`**: Orquestra as duas fases do consenso via HTTP/REST (`ProporBlocoConsorcio` envia propostas para `/api/v1/blocos/propor`, coleta assinaturas `Ed25519` e propaga o bloco selado via `/api/v1/blocos/confirmar`) e executa a sincronização automática (`SincronizarBlockchain`).
* **`servidor/blockchain_negocio.go`**: Conecta as regras financeiras da blockchain ao fluxo de caronas (recarga, bloqueio em *escrow*, *split* multi-empresa, multa de cancelamento tardio e descoberta de chaves públicas entre empresas).
* **`servidor/coordenacao_distribuida.go` & `servidor/busca_distribuida.go`**: Busca distribuída por DFS entre empresas e protocolo **Two-Phase Commit (2PC)** integrado ao bloqueio de saldo em *Escrow*.
* **`servidor/http.go` & `servidor/servidor.go`**: Servidores concorrentes que escutam simultaneamente requisições REST (entre empresas) e sockets TCP (clientes CLI).
* **`dominio/`**: Estruturas de negócio (`Usuario` com par de chaves Ed25519, `Trecho`, `Reserva`, `TransacaoLocal`, `TransacaoCoordenador`) e persistência em disco.
* **`configuracao/`**: Leitura e validação estrita dos arquivos JSON de cada nó (IDs, URLs, portas TCP/HTTP e chaves públicas/privadas do consórcio).
* **`cmd/cliente/`**: Terminal interativo CLI para motoristas e passageiros.
* **`cmd/servidor/`**: Ponto de entrada dos nós servidores.
* **`cmd/gerar_chaves/`**: Utilitário para gerar pares de chaves `Ed25519` válidos para os arquivos de configuração das empresas.
* **`cmd/emulador/`**: Script de emulação ponta a ponta (`cmd/emulador/main.go`) que se conecta via sockets TCP simultaneamente às três empresas do consórcio para automatizar o povoamento do *Ledger* — cadastrando motoristas e passageiros, publicando trechos interligados entre A, B e C, realizando recargas, executando uma reserva multi-empresa com *Escrow* e *Split* atômico, registrando avaliações mútuas e simulando um cancelamento tardio com retenção de multa de 20%.

---

## 4. Comunicação e Protocolos (TCP e API REST)

### Comunicação Cliente $\leftrightarrow$ Servidor (TCP Puro)
* Conexões TCP de curta duração utilizando JSON delimitado por quebra de linha (`\n`).
* Ações suportadas: `CADASTRAR_USUARIO`, `LOGIN`, `CADASTRAR_ROTA`, `LISTAR_ROTAS_MOTORISTA`, `CANCELAR_ROTA`, `BUSCAR_ITINERARIO`, `RESERVAR_ITINERARIO`, `LISTAR_RESERVAS_PASSAGEIRO`, `CONCLUIR_VIAGEM`, `CANCELAR_RESERVA`, `RECARREGAR_TOKENS`, `AVALIAR_USUARIO`, `CONSULTAR_CARTEIRA` e `AUDITAR_BLOCKCHAIN`.

### Comunicação Servidor $\leftrightarrow$ Servidor (API REST / HTTP)
* `GET /api/v1/empresa`: Identidade do nó.
* `POST /api/v1/itinerarios/buscar`: Consulta de trechos disponíveis para composição de rotas.
* `POST /api/v1/transacoes/{tx_id}/prepare | commit | abort | cancelar | forcar_cancelamento`: Protocolo 2PC de reserva de assentos.
* `GET /api/v1/usuarios/{usuario_id}/chave`: Descoberta da chave pública Ed25519 de motoristas/passageiros de empresas parceiras para *split* de pagamento e avaliações.
* `GET /api/v1/blocos/cadeia`: Retorna o *Ledger* completo do nó para sincronização e auditoria.
* `POST /api/v1/blocos/propor`: Fase 1 do consenso — submete um bloco candidato para validação e assinatura dos pares.
* `POST /api/v1/blocos/confirmar`: Fase 2 do consenso — entrega o bloco selado com quórum para persistência nos pares.

---

## 5. Pré-requisitos e Instalação

* **Go 1.27** (ou versão compatível especificada em `go.mod`).
* **Docker** e **Docker Compose** (para execução em contêineres isolados).
* `make` (opcional, para atalhos de gerenciamento).

Para compilar localmente:

    go mod download
    go build ./...

---

## 6. Configuração das Empresas e Chaves Criptográficas

Cada instância recebe um arquivo JSON via flag `-config`. Os arquivos para execução em contêineres ficam em `config/docker/empresa_a.json`, `empresa_b.json` e `empresa_c.json`.

Para gerar novos pares de chaves `Ed25519` para as três empresas:

    go run ./cmd/gerar_chaves/main.go

Exemplo de configuração (`config/docker/empresa_a.json`):

    {
      "empresa": {
        "id": "empresa_a",
        "nome": "VaiJunto",
        "url": "http://172.16.201.4:8081",
        "chave_publica": "<CHAVE_PUBLICA_EMPRESA_A>"
      },
      "chave_privada": "<CHAVE_PRIVADA_EMPRESA_A>",
      "endereco_tcp": "0.0.0.0:8080",
      "endereco_http": "0.0.0.0:8081",
      "diretorio_dados": "../../dados_empresas/empresa_a",
      "pares": [
        {
          "id": "empresa_b",
          "nome": "Empresa B",
          "url": "http://172.16.201.2:8081",
          "chave_publica": "<CHAVE_PUBLICA_EMPRESA_B>"
        },
        {
          "id": "empresa_c",
          "nome": "Empresa C",
          "url": "http://172.16.201.5:8081",
          "chave_publica": "<CHAVE_PUBLICA_EMPRESA_C>"
        }
      ]
    }

> **Importante:** Ao rodar em contêineres Docker, `endereco_tcp` e `endereco_http` devem utilizar `0.0.0.0` para aceitar conexões externas mapeadas pelo host, e a `chave_publica` de cada par deve coincidir exatamente com a chave declarada no JSON da respectiva empresa.

---

## 7. Manual de Execução (Docker e Local)

### Execução Distribuída com Docker (Ambiente de Laboratório)

Em cada computador do consórcio, configure o `docker-compose.yml` apontando para o arquivo `config/docker/empresa_x.json` correspondente e execute:

    # Subir o servidor em segundo plano (compilando a imagem)
    make docker-up

    # Acompanhar logs em tempo real (consenso, auditoria e 2PC)
    make docker-logs

    # Derrubar os contêineres
    make docker-down

    # Limpar dados persistidos e resetar o Ledger para o Bloco #0 (Gênesis)
    make clean-data

### Execução Local (Sem Docker)

Abra três terminais distintos para os servidores:

    go run ./cmd/servidor -config config/empresa_a.json
    go run ./cmd/servidor -config config/empresa_b.json
    go run ./cmd/servidor -config config/empresa_c.json

### Povoamento Automatizado do Consórcio (Emulador)

Para demonstrar o sistema com histórico já populado na Blockchain (sem precisar cadastrar usuários, rotas e transações manualmente um a um), execute o emulador a partir de qualquer máquina com acesso à rede do laboratório informando os endereços TCP das três empresas:

```bash
go run ./cmd/emulador/main.go -a <IP_EMPRESA_A>:8080 -b <IP_EMPRESA_B>:8080 -c <IP_EMPRESA_C>:8090
```
---

## 8. Manual de Uso do Cliente CLI

O cliente pode ser executado diretamente via Go ou por meio do contêiner CLI configurado no `docker-compose.yml`:

    # Via Go instalado no host
    go run ./cmd/cliente/main.go <IP_DO_SERVIDOR>:<PORTA_TCP>

    # Ou via contêiner Docker (sem exigir Go no host)
    docker compose run --rm cliente_caronas <IP_DO_SERVIDOR>:<PORTA_TCP>

### Fluxo Operacional no Terminal

* **Motorista:**
  1. `Cadastro / Login`: Gera automaticamente um ID único e um par de chaves `Ed25519` no servidor.
  2. `1 - Adicionar Rota Completa`: Cadastra cidades de parada, horários, assentos e valor em tokens por trecho.
  3. `4 - Minha Carteira e Reputação (Blockchain)`: Exibe chave pública, saldo disponível recebido pelas corridas e média das avaliações.
  4. `5 - Avaliar Passageiro`: Registra nota (1 a 5) vinculada a uma viagem.
  5. `6 - Auditar Histórico da Blockchain (Ledger)`: Sincroniza e exibe todos os blocos selados, hashes e assinaturas validadores.

* **Passageiro:**
  1. `6 - Recarregar Tokens`: Emite tokens na blockchain para a carteira do passageiro.
  2. `1 - Buscar e Reservar Itinerário`: Compõe rotas multi-empresa e bloqueia o valor total em *Escrow*.
  3. `2 - Minhas Reservas`: Lista reservas com seu status (`ATIVA` ou `CONCLUIDA`) e IDs.
  4. `3 - Concluir Viagem`: Libera o *Escrow* e executa o *split* atômico de pagamento para todos os motoristas envolvidos.
  5. `4 - Cancelar Reserva`: Cancela a viagem (com opção de simular cancelamento tardio para acionar a retenção de multa de 20%).
  6. `7 - Avaliar Motorista` e `8 - Consultar Reputação Pública de Usuário`: Registro e consulta pública de notas entre empresas.
  7. `9 - Auditar Histórico da Blockchain (Ledger)`: Auditoria completa da cadeia de blocos.

---

## 9. Testes Automatizados e Roteiro de Auditoria (Fraude e Falhas)

### Suíte de Testes Unitários e de Integração

Para executar toda a suíte do projeto (comprovando que as funcionalidades do PBL 1 e PBL 2 permanecem íntegras junto às novidades do PBL 3):

    go test -v ./...

Para executar **apenas** os novos testes desenvolvidos especificamente para o **PBL 3**:

    go test -v ./blockchain && go test -v ./servidor -run "TestEtapa2|TestConsensoDistribuidoQuorumESincronizacaoHTTP"

#### O que cada novo teste do PBL 3 valida (`PASS`)

* **`blockchain/TestFluxoFinanceiroEscrowSplitEGastoDuplo`**: Valida todo o ciclo econômico na máquina de estados da blockchain (*World State*). Comprova que a recarga de tokens credita o saldo disponível, o bloqueio em *Escrow* move o valor para saldo bloqueado, tentativas de **gasto duplo** (reutilizar saldo já comprometido ou reservar acima do saldo livre) são rejeitadas, o *split* distribui os valores corretos aos destinatários, o cancelamento estorna adequadamente e a média de reputação é calculada de forma determinística.
* **`blockchain/TestDeteccaoAdulteracaoERecuperacaoPorMaioria`**: Simula a violação direta de um bloco gravado no histórico local (`ledger.json`). Comprova que a auditoria detecta a quebra do encadeamento `SHA-256` ou das assinaturas `Ed25519` dos validadores e substitui automaticamente a cadeia corrompida pela cópia íntegra validada pela maioria do consórcio.
* **`servidor/TestConsensoDistribuidoQuorumESincronizacaoHTTP`**: Sobe múltiplos servidores HTTP reais e testa a votação distribuída por quórum de maioria simples ($\lfloor N/2 \rfloor + 1$). Comprova que um nó proponente coleta assinaturas dos pares via REST, sela o bloco ao atingir o quórum mínimo e permite que outros nós sincronizem a cadeia pela rede.
* **`servidor/TestEtapa2_ReservaEscrowSplitConclusaoEAvaliacao`**: Testa a integração ponta a ponta entre o protocolo **Two-Phase Commit (2PC)** das vagas e a **Blockchain** entre três empresas (`empresa_a`, `empresa_b` e `empresa_c`). Comprova que: (1) a reserva inter-empresas bloqueia o valor total em *Escrow*; (2) se uma segunda reserva exceder o saldo livre, ela falha **e o *hold* físico do assento no 2PC é abortado** (atomicidade entre vaga e pagamento); (3) a conclusão da viagem executa o *split* atômico para motoristas de empresas distintas em um único bloco; e (4) uma avaliação registrada em A é auditada com sucesso a partir de C.
* **`servidor/TestEtapa2_CancelamentoTardioRetemMultaNaRede`**: Valida a aplicação automática da política de cancelamento tardio sobre o *Escrow*. Comprova que a rede devolve **80%** do valor ao passageiro, repassa os **20%** de multa ao motorista e grava na blockchain o estorno, o repasse da multa e a ocorrência reputacional.
* **`servidor/TestEtapa2_SincronizacaoDiscoEntreHTTPeTCP`**: Valida a consistência entre blocos persistidos no disco via fluxo HTTP REST e consultas subsequentes atendidas pelo servidor TCP, garantindo que saldos e avaliações atualizados por pares remotos sejam refletidos imediatamente sem leituras obsoletas em memória.

### Demonstração de Tolerância a Falhas e Adulteração
1. **Queda de Nó (Quórum 2/3):** Derrube o contêiner da `empresa_c` (`make docker-down`). Realize recargas ou reservas nas empresas A e B — o consenso continua operando normalmente com 2 assinaturas. Ao religar a `empresa_c` (`make docker-up`), ela sincroniza automaticamente os blocos perdidos via `GET /api/v1/blocos/cadeia`.
2. **Detecção de Fraude no Disco:** Edite manualmente o arquivo `./dados_empresas/empresa_a/ledger.json`, alterando o `"valor"` de uma transação já gravada. Ao acionar a opção **Auditar Histórico da Blockchain** no cliente, a `empresa_a` detecta a quebra do hash `SHA-256` / assinatura `Ed25519`, rejeita a cópia local corrompida e restaura automaticamente o histórico íntegro a partir das empresas B e C.

---

## 10. Limites Conhecidos e Evolução Histórica

* **Custódia de Chaves:** Para simplificar a interface CLI em terminal puro, as chaves privadas `Ed25519` dos usuários são geradas e armazenadas no diretório protegido da empresa onde o usuário se cadastrou; em um cenário de produção externa, cada cliente assinaria as transações localmente antes do envio.
* **Escalabilidade do *World State*:** O estado atual das contas é recalculado integralmente a partir do Bloco #0 a cada consulta, garantindo consistência absoluta para o volume de transações do consórcio sem necessidade de banco auxiliar (como LevelDB).
* **Histórico do Projeto:**
  * **PBL 1:** Arquitetura centralizada cliente-servidor via TCP (`PBL1.md`).
  * **PBL 2:** Arquitetura distribuída entre empresas via REST + Two-Phase Commit (2PC) para reservas compostas.
  * **PBL 3:** Governança descentralizada, pagamentos em *Escrow*, *Split* atômico, reputação e auditoria via Blockchain Permissionada.
