package main
import (
    "bufio"
    "fmt"
    "os"
    "strings"
    "github.com/ethereum/go-ethereum/crypto"
)
func main() {
    line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
    pk := strings.TrimPrefix(strings.TrimSpace(line), "0x")
    key, err := crypto.HexToECDSA(pk)
    if err != nil { fmt.Fprintln(os.Stderr, err); os.Exit(1) }
    fmt.Print(crypto.PubkeyToAddress(key.PublicKey).Hex())
}
