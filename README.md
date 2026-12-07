# VaiJunto — Problema 3: ledger distribuído

Sistema acadêmico em Go para um consórcio de empresas de caronas. Cada empresa mantém seu próprio servidor, seus usuários e seus dados locais. O ledger de créditos e reputação é replicado e validado pelos nós do consórcio, sem banco central compartilhado.

## O que o sistema demonstra

- Três empresas com identidades Ed25519 estáveis e quórum de maioria para confirmar blocos.
- Tokens emitidos por empresas cadastradas no consórcio; cada transação tem assinatura verificável.
- Escrow associado à identidade do passageiro e ao ID da reserva, com prevenção de gasto duplo e replay.
- Reserva distribuída: os créditos são bloqueados antes do commit das vagas.
- Conclusão da viagem: os pagamentos dos trechos são liberados juntos em um bloco.
- Cancelamento calculado pelo servidor com base na hora de partida; cancelamento tardio devolve 80%, retém 20% para os motoristas e registra ocorrência.
- Avaliação limitada a participantes de uma viagem concluída, pública, imutável e vinculada às chaves dos usuários.
- Ausências verificadas contra os horários de partida registrados no escrow; ocorrências e denúncias ficam no ledger e não dependem da base local da empresa do autor.
- Migração de reputação por transação assinada pela identidade antiga, mantendo o histórico ao trocar de empresa.
- Consulta de carteira e auditoria da cadeia completa por qualquer usuário autenticado.
- Sessões aleatórias com validade de 8 horas; ações não aceitam apenas um ID de usuário fornecido pelo cliente.
- Cada nó mantém sua cópia local do ledger; blocos e transações são verificados por hash e assinatura.

## Requisitos

- Go 1.27 ou versão compatível com `go.mod`.
- Docker Compose para subir a emulação local das três empresas.

## Gerar identidades das empresas

Na raiz do projeto, execute uma vez:

```bash
go run ./cmd/gerar_chaves
```

O comando cria pares Ed25519 novos, atualiza as chaves públicas nos seis arquivos de configuração e grava as chaves privadas em `.env.local`. Esse arquivo é ignorado pelo Git e não deve ser enviado ao repositório. Cada nó valida que a chave privada local corresponde à chave pública anunciada e recusa iniciar se faltar uma chave de qualquer empresa.

Se as chaves anteriores já foram publicadas, gere identidades novas antes da apresentação. Não reutilize os segredos antigos.

## Emulação local com Docker

O Compose inicia três servidores isolados, cada um com seu diretório de dados e sua chave privada:

```bash
docker compose --env-file .env.local up --build -d
docker compose --env-file .env.local logs -f
```

Abra o cliente interativo:

```bash
docker compose --env-file .env.local --profile cli run --rm cliente
```

As portas TCP são 8080, 8090 e 8100; as portas REST são 8081, 8091 e 8101. Os dados ficam em `dados_empresas/empresa_a`, `dados_empresas/empresa_b` e `dados_empresas/empresa_c`.

Para parar os nós:

```bash
docker compose --env-file .env.local down
```

## Executar sem Docker

Carregue os segredos do arquivo `.env.local` na sessão do terminal. Em PowerShell:

```powershell
Get-Content .env.local | Where-Object { $_ -match '^[^#].*=' } | ForEach-Object {
  $nome, $valor = $_.Split('=', 2)
  Set-Item "Env:$nome" $valor
}
```

Em três terminais separados, inicie uma instância por empresa:

```bash
go run ./cmd/servidor -config config/empresa_a.json
go run ./cmd/servidor -config config/empresa_b.json
go run ./cmd/servidor -config config/empresa_c.json
```

Inicie o cliente apontando para a empresa desejada:

```bash
go run ./cmd/cliente 127.0.0.1:8080
```

## Apresentação em computadores diferentes

Use um computador por empresa. Gere as identidades uma única vez e distribua os arquivos de configuração pública (`config/empresa_*.json`) para todos os nós. Em cada computador, mantenha no `.env.local` somente a variável privada correspondente àquela empresa. Configure `endereco_tcp` e `endereco_http` para escutar em `0.0.0.0` e altere `empresa.url` e `pares[].url` para os IPs alcançáveis dos outros computadores. Libere no firewall a porta TCP do cliente e a porta HTTP entre empresas. Não copie a chave privada de um nó para outro.

Com três nós, o quorum é dois. Assim, uma operação continua quando um nó fica fora do ar. Para a demonstração de integridade, interrompa um nó, confirme uma operação com os outros dois, reinicie o nó e observe a sincronização. Também é possível alterar um bloco local para mostrar a rejeição da cadeia adulterada e sua substituição por uma cópia validada de um par.

## Testes e verificações

```bash
go test ./...
go test -race ./...
go vet ./...
go build ./...
```

Os testes cobrem emissão autorizada, escrow, gasto duplo, replay, split de pagamento, avaliação, migração de reputação, horário e duplicidade de ocorrências, detecção de adulteração, quórum e sessões. Os cenários de apresentação com Docker e computadores distintos devem ser executados no laboratório.

## Estrutura

- `blockchain`: transações assinadas, blocos, regras do ledger, saldos e reputação.
- `configuracao`: leitura e validação das identidades e endereços dos nós.
- `dominio`: usuários, trechos, reservas, transações distribuídas e persistência local.
- `servidor`: cliente TCP, API entre empresas, coordenação das reservas e consenso.
- `cmd/cliente`: interface de terminal para motorista e passageiro.
- `cmd/servidor`: inicialização de uma instância empresarial.
- `cmd/gerar_chaves`: rotação de identidades do consórcio sem gravar segredos nos JSONs.
