package main

import (
	"fmt"
	"projeto_redes/blockchain"
)

func main() {
	empresas := []string{"empresa_a", "empresa_b", "empresa_c"}
	for _, emp := range empresas {
		pub, priv, err := blockchain.GerarParDeChaves()
		if err != nil {
			panic(err)
		}
		fmt.Printf("=== %s ===\n", emp)
		fmt.Printf("  \"chave_publica\": \"%s\"\n", pub)
		fmt.Printf("  \"chave_privada\": \"%s\"\n\n", priv)
	}
}