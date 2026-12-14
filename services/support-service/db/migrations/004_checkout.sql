-- +migrate Up
-- One test wallet per account. Only the local checkout driver can debit it.
CREATE TABLE IF NOT EXISTS test_wallet (
  user_id BIGINT PRIMARY KEY,
  balance_fen BIGINT NOT NULL DEFAULT 100000 CHECK (balance_fen >= 0)
);
CREATE UNIQUE INDEX IF NOT EXISTS uk_checkout_txn ON t_payment(pay_channel, transaction_no)
  WHERE pay_channel IN ('wallet','alipay_sandbox') AND transaction_no IS NOT NULL;

-- +migrate Down
DROP INDEX IF EXISTS uk_checkout_txn;
DROP TABLE IF EXISTS test_wallet;
