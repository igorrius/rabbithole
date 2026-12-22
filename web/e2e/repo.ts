import { execFileSync } from "node:child_process";
import { mkdirSync, rmSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";

const STUBS = {
  "third_party/sarama/go.mod": "module github.com/IBM/sarama\n\ngo 1.24\n",
  "third_party/sarama/sarama.go": `package sarama

import "context"

type ConsumerGroupSession interface{}
type ConsumerGroupClaim interface{}
type ConsumerGroupHandler interface {
	Setup(ConsumerGroupSession) error
	Cleanup(ConsumerGroupSession) error
	ConsumeClaim(ConsumerGroupSession, ConsumerGroupClaim) error
}
type ConsumerGroup interface {
	Consume(ctx context.Context, topics []string, handler ConsumerGroupHandler) error
}
`,
};

const NAMES = ["orders", "payments", "shipments", "customers", "invoices", "refunds", "warehouses", "notifications"];

const handlers = (body: string) => `package handlers

import (
	"net/http"

	"example.com/shop/internal/application/checkout"
)

${NAMES.map(
  (n) => `// ${title(n)}WithAVeryDescriptiveName serves ${n}.
func ${title(n)}WithAVeryDescriptiveName(w http.ResponseWriter, r *http.Request) {
	checkout.ValidateAndCalculateTotals(r.Context(), ${body})
}
`,
).join("\n")}`;

const title = (s: string) => s[0].toUpperCase() + s.slice(1);

const checkout = (limit: string, extra: string) => `package checkout

import "context"

// Limit is the largest order.
const Limit = ${limit}

// ValidateAndCalculateTotals checks an order and returns its total. The comment is long enough to need more than one line in a narrow window.
func ValidateAndCalculateTotals(ctx context.Context, quantity int) int {
	if quantity > Limit {
		return 0
	}
${extra}	return quantity * price(ctx)
}

func price(ctx context.Context) int { return 3 }
`;

/** A long file that changes only at its beginning. */
const stock = (shelves: string) => `package stock

// Shelves is how many there are.
const Shelves = ${shelves}

${Array.from({ length: 12 }, (_, i) => `func row${i}(n int) int {
	n += ${i}
	return n
}
`).join("\n")}
// Last is the number of the last shelf.
func Last() int {
	return Shelves - 1
}
`;

/** Languages of which only the structure is known. */
const page = (limit: string) => `import { memo } from "react";

interface Props {
  orders: { id: string; quantity: number }[];
}

/** Shows the orders of a customer. */
export const OrdersOfACustomerWithAVeryLongName = memo(function Orders({ orders }: Props) {
  return (
    <ul className="orders">
      {orders.filter((o) => o.quantity < ${limit}).map((o) => (
        <li key={o.id}>{o.quantity}</li>
      ))}
    </ul>
  );
});

export function total(orders: Props["orders"]): number {
  return orders.reduce((sum, o) => sum + o.quantity, 0);
}
`;
const report = (title: string) => `"""Reports for the accountants."""


class MonthlyReport:
    def render(self, rows):
        # The title is the first row.
        return ["${title}"] + [str(r) for r in rows]
`;

const BASE: Record<string, string> = {
  "web/src/orders/OrdersOfACustomer.tsx": page("10"),
  "tools/monthly_report.py": report("Report"),
  ...STUBS,
  "go.mod": `module example.com/shop

go 1.24

require github.com/IBM/sarama v1.0.0

replace github.com/IBM/sarama => ./third_party/sarama
`,
  "README.md": "# Shop\n",
  "main.go": `package main

import (
	"net/http"

	"example.com/shop/internal/interface/http/handlers"
)

func main() {
	mux := http.NewServeMux()
${NAMES.map((n) => `	mux.HandleFunc("POST /api/v1/organizations/{organization}/${n}/{id}/actions", handlers.${title(n)}WithAVeryDescriptiveName)`).join("\n")}
	_ = http.ListenAndServe("127.0.0.1:0", mux)
}
`,
  "internal/interface/http/handlers/handlers.go": handlers("1"),
  "internal/application/checkout/checkout.go": checkout("10", ""),
  "internal/application/checkout/old.go": "package checkout\n\n// RoundToWholeCents is not needed any more.\nfunc RoundToWholeCents(v float64) int { return int(v) }\n",
  "internal/application/checkout/checkout_test.go": `package checkout

import (
	"context"
	"testing"
)

func TestValidateAndCalculateTotalsRejectsTooLargeOrders(t *testing.T) {
	if ValidateAndCalculateTotals(context.Background(), Limit+1) != 0 {
		t.Fatal("accepted")
	}
}
`,
  "internal/domain/stock/stock.go": stock("8"),
  // Two files of one name, neither of them changed.
  "internal/domain/orders/model.go": "package orders\n\n// Order is what a customer buys.\ntype Order struct{ ID string }\n",
  "internal/domain/payments/model.go": "package payments\n\n// Payment pays for an order.\ntype Payment struct{ ID string }\n",
  // An interface with two implementations and one with a single one, all unchanged.
  "internal/domain/ledger/ledger.go": `package ledger

// Ledger keeps what was paid.
type Ledger interface {
	Book(amount int) error
}

type Clock interface{ Now() int }

type Desk struct {
	Ledger Ledger
	Clock  Clock
}

func (d *Desk) Pay(amount int) error {
	return d.Ledger.Book(amount + d.Clock.Now())
}

type wall struct{}

func (wall) Now() int { return 1 }

func New(l Ledger) *Desk { return &Desk{Ledger: l, Clock: wall{}} }
`,
  "internal/infrastructure/ledgers/ledgers.go": `package ledgers

type Memory struct{ sum int }

func (m *Memory) Book(amount int) error {
	m.sum += amount
	return nil
}

type Nothing struct{}

func (Nothing) Book(int) error { return nil }
`,
  // The handler comes in from elsewhere, as with wrappers in real services.
  "internal/interface/kafka/consumergroup/runner.go": `package consumergroup

import (
	"context"

	"github.com/IBM/sarama"
)

type Runner struct {
	Group   sarama.ConsumerGroup
	Topics  []string
	Handler sarama.ConsumerGroupHandler
}

func (r *Runner) Run(ctx context.Context) error {
	return r.Group.Consume(ctx, r.Topics, r.Handler)
}
`,
};

const HEAD: Record<string, string | null> = {
  "web/src/orders/OrdersOfACustomer.tsx": page("20"),
  "tools/monthly_report.py": report("Monthly report"),
  "internal/application/checkout/checkout.go": checkout("20", "\tif quantity < 1 {\n\t\treturn 0\n\t}\n"),
  "internal/application/checkout/old.go": null,
  "internal/interface/http/handlers/handlers.go": handlers("2"),
  "internal/interface/http/handlers/a_file_with_a_rather_long_name_that_does_not_fit.go": "package handlers\n\n// Version of the API.\nconst Version = 2\n",
  "internal/domain/stock/stock.go": stock("9"),
  // Four things the rules find: two in the code, and that neither code nor tests use it.
  "internal/domain/stock/supplier.go": `package stock

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"
)

var supplier = http.Client{Timeout: 5 * time.Second}

// Ordered asks the supplier how many shelves are on their way.
func Ordered(address string) int {
	resp, err := supplier.Get(address)
	if err != nil {
		return 0
	}
	var answer struct{ Shelves string }
	if err := json.NewDecoder(resp.Body).Decode(&answer); err != nil {
		return 0
	}
	n, _ := strconv.Atoi(answer.Shelves)
	return n
}
`,
  "README.md": "# Shop\n\nSells things.\n",
};

/** A small service with long names, a change on a branch, and everything the panels can show. */
export function makeRepo(dir: string): void {
  const git = (...args: string[]) => execFileSync("git", ["-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", ...args], { cwd: dir });
  const write = (files: Record<string, string | null>) => {
    for (const [name, text] of Object.entries(files)) {
      const path = join(dir, name);
      if (text === null) rmSync(path);
      else {
        mkdirSync(dirname(path), { recursive: true });
        writeFileSync(path, text);
      }
    }
  };
  mkdirSync(dir, { recursive: true });
  git("init", "-q", "-b", "main");
  write(BASE);
  git("add", "-A");
  git("commit", "-qm", "base");
  git("checkout", "-qb", "feature/checkout-limits");
  write(HEAD);
  git("add", "-A");
  git("commit", "-qm", "head");
}
