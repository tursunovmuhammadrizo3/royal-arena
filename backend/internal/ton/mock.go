package ton

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/shopspring/decimal"
)

type SentTransfer struct {
	Destination string
	Amount      decimal.Decimal
	Comment     string
	TxHash      string
}

type MockClient struct {
	mu         sync.Mutex
	balance    decimal.Decimal
	incoming   []IncomingTransaction
	sent       []SentTransfer
	seq        int64
	balanceErr error
	sendErr    error
	fetchErr   error
}

func NewMockClient(initialBalance decimal.Decimal) *MockClient {
	if initialBalance.IsNegative() {
		initialBalance = decimal.Zero
	}
	return &MockClient{
		balance:  initialBalance,
		incoming: make([]IncomingTransaction, 0),
		sent:     make([]SentTransfer, 0),
	}
}

func (c *MockClient) SetBalance(balance decimal.Decimal) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if balance.IsNegative() {
		balance = decimal.Zero
	}
	c.balance = balance
}

func (c *MockClient) SetBalanceError(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.balanceErr = err
}

func (c *MockClient) SetSendError(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sendErr = err
}

func (c *MockClient) SetFetchError(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.fetchErr = err
}

func (c *MockClient) EnqueueIncoming(tx IncomingTransaction) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.incoming = append(c.incoming, tx)
}

func (c *MockClient) SentTransfers() []SentTransfer {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]SentTransfer, len(c.sent))
	copy(out, c.sent)
	return out
}

func (c *MockClient) FetchTransactions(ctx context.Context, walletAddress string, limit int) ([]IncomingTransaction, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.fetchErr != nil {
		return nil, c.fetchErr
	}
	if limit <= 0 || len(c.incoming) == 0 {
		return []IncomingTransaction{}, nil
	}
	if limit > len(c.incoming) {
		limit = len(c.incoming)
	}
	out := make([]IncomingTransaction, limit)
	copy(out, c.incoming[:limit])
	return out, nil
}

func (c *MockClient) GetBalance(ctx context.Context) (decimal.Decimal, error) {
	if err := ctx.Err(); err != nil {
		return decimal.Zero, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.balanceErr != nil {
		return decimal.Zero, c.balanceErr
	}
	return c.balance, nil
}

func (c *MockClient) SendTON(ctx context.Context, destination string, amount decimal.Decimal, comment string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	dest := strings.TrimSpace(destination)
	if dest == "" {
		return "", fmt.Errorf("destination address is empty")
	}
	if amount.LessThanOrEqual(decimal.Zero) {
		return "", fmt.Errorf("amount must be positive")
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.sendErr != nil {
		return "", c.sendErr
	}
	if c.balance.LessThan(amount) {
		return "", fmt.Errorf("mock hot wallet insufficient balance: have %s TON, need %s TON", c.balance.StringFixed(moneyScale), amount.StringFixed(moneyScale))
	}

	c.balance = c.balance.Sub(amount)
	c.seq++
	txHash := fmt.Sprintf("mock_tx_%d", c.seq)
	c.sent = append(c.sent, SentTransfer{
		Destination: dest,
		Amount:      amount,
		Comment:     comment,
		TxHash:      txHash,
	})
	return txHash, nil
}

func (c *MockClient) Close() {}
