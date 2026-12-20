package ton

import (
	"context"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/shopspring/decimal"
	"github.com/xssnick/tonutils-go/address"
	"github.com/xssnick/tonutils-go/liteclient"
	"github.com/xssnick/tonutils-go/tlb"
	"github.com/xssnick/tonutils-go/ton"
	tonwallet "github.com/xssnick/tonutils-go/ton/wallet"
)

type WalletSender interface {
	GetBalance(ctx context.Context) (decimal.Decimal, error)
	SendTON(ctx context.Context, destination string, amount decimal.Decimal, comment string) (string, error)
	Close()
}

type HotWalletSender struct {
	pool   *liteclient.ConnectionPool
	api    *ton.APIClient
	wallet *tonwallet.Wallet
}

func NewHotWalletSender(ctx context.Context, liteConfigURL string, mnemonic string) (*HotWalletSender, error) {
	seedWords := strings.Fields(strings.TrimSpace(mnemonic))
	if len(seedWords) != 12 && len(seedWords) != 24 {
		return nil, fmt.Errorf("invalid TON_HOT_WALLET_MNEMONIC word count: %d", len(seedWords))
	}

	pool := liteclient.NewConnectionPool()
	if err := pool.AddConnectionsFromConfigUrl(ctx, strings.TrimSpace(liteConfigURL)); err != nil {
		pool.Stop()
		return nil, fmt.Errorf("connect ton liteclient: %w", err)
	}

	api := ton.NewAPIClient(pool)
	w, err := walletFromSeedWords(api, seedWords)
	if err != nil {
		pool.Stop()
		return nil, fmt.Errorf("init hot wallet from seed: %w", err)
	}

	return &HotWalletSender{
		pool:   pool,
		api:    api,
		wallet: w,
	}, nil
}

func walletFromSeedWords(api tonwallet.TonAPI, seedWords []string) (*tonwallet.Wallet, error) {
	w, err := tonwallet.FromSeedWithOptions(api, seedWords, tonwallet.V4R2)
	if err == nil {
		return w, nil
	}
	bipW, bipErr := tonwallet.FromSeedWithOptions(api, seedWords, tonwallet.V4R2, tonwallet.WithBIP39(true))
	if bipErr == nil {
		return bipW, nil
	}
	return nil, err
}

func (s *HotWalletSender) GetBalance(ctx context.Context) (decimal.Decimal, error) {
	stickyCtx := s.pool.StickyContext(ctx)
	block, err := s.api.CurrentMasterchainInfo(stickyCtx)
	if err != nil {
		return decimal.Zero, fmt.Errorf("fetch masterchain info: %w", err)
	}

	coins, err := s.wallet.GetBalance(stickyCtx, block)
	if err != nil {
		return decimal.Zero, fmt.Errorf("fetch hot wallet balance: %w", err)
	}

	return decimal.NewFromBigInt(coins.Nano(), -9), nil
}

func (s *HotWalletSender) SendTON(ctx context.Context, destination string, amount decimal.Decimal, comment string) (string, error) {
	if amount.LessThanOrEqual(decimal.Zero) {
		return "", fmt.Errorf("transfer amount must be positive")
	}

	destAddr, err := address.ParseAddr(strings.TrimSpace(destination))
	if err != nil {
		return "", fmt.Errorf("parse destination address: %w", err)
	}

	coins, err := tlb.FromTON(amount.StringFixed(9))
	if err != nil {
		return "", fmt.Errorf("convert amount to ton coins: %w", err)
	}

	stickyCtx := s.pool.StickyContext(ctx)
	tx, _, err := s.wallet.TransferWaitTransaction(stickyCtx, destAddr, coins, comment)
	if err != nil {
		return "", fmt.Errorf("transfer ton: %w", err)
	}

	return hex.EncodeToString(tx.Hash), nil
}

func (s *HotWalletSender) Close() {
	s.pool.Stop()
}
