import argparse
import json
import random
from collections.abc import Iterator
from dataclasses import dataclass
from pathlib import Path
from tempfile import NamedTemporaryFile


@dataclass(frozen=True)
class Scenario:
    name: str
    weight: int
    amount_cents_range: tuple[int, int]
    country_mismatch_probability: float
    new_device_probability: float


COUNTRIES = ("ES", "PT", "FR", "DE", "IT", "NL", "GB", "US")
SPLIT_SIZES = (("train", 4_200), ("validation", 900), ("test", 900))
DEFAULT_SEED = 42
DEFAULT_OUTPUT = Path(__file__).with_name("data") / "synthetic_transactions.jsonl"

# Both classes can have high amounts, a country mismatch, or a new device.
LEGITIMATE_SCENARIOS = (
    Scenario("routine_purchase", 74, (300, 60_000), 0.04, 0.10),
    Scenario("travel_purchase", 10, (1_000, 160_000), 0.90, 0.28),
    Scenario("large_purchase", 9, (85_000, 320_000), 0.10, 0.15),
    Scenario("device_change", 7, (800, 135_000), 0.06, 1.00),
)
FRAUD_SCENARIOS = (
    Scenario("stolen_card", 55, (2_500, 220_000), 0.52, 0.72),
    Scenario("account_takeover", 30, (10_000, 300_000), 0.21, 0.80),
    Scenario("card_testing", 15, (50, 4_500), 0.18, 0.55),
)


def generate_transactions(seed: int) -> Iterator[dict[str, object]]:
    rng = random.Random(seed)
    legitimate_weights = [scenario.weight for scenario in LEGITIMATE_SCENARIOS]
    fraud_weights = [scenario.weight for scenario in FRAUD_SCENARIOS]
    transaction_number = 0

    for split, size in SPLIT_SIZES:
        fraud_count = size // 20
        legitimate = rng.choices(
            LEGITIMATE_SCENARIOS, weights=legitimate_weights, k=size - fraud_count
        )
        fraudulent = rng.choices(FRAUD_SCENARIOS, weights=fraud_weights, k=fraud_count)
        examples = [(False, scenario) for scenario in legitimate]
        examples.extend((True, scenario) for scenario in fraudulent)
        rng.shuffle(examples)

        for is_fraud, scenario in examples:
            transaction_number += 1
            billing_country = rng.choice(COUNTRIES)
            purchase_country = billing_country
            if rng.random() < scenario.country_mismatch_probability:
                purchase_country = rng.choice(
                    [country for country in COUNTRIES if country != billing_country]
                )

            yield {
                "split": split,
                "isFraud": is_fraud,
                "scenario": scenario.name,
                "transaction": {
                    "transactionId": f"sim-{seed:08x}-{transaction_number:05d}",
                    "amountCents": rng.randint(*scenario.amount_cents_range),
                    "billingCountry": billing_country,
                    "purchaseCountry": purchase_country,
                    "newDevice": rng.random() < scenario.new_device_probability,
                },
            }


def write_dataset(path: Path, seed: int) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    temporary_path = None
    try:
        with NamedTemporaryFile(
            mode="w", encoding="utf-8", newline="\n", dir=path.parent, delete=False
        ) as output:
            temporary_path = Path(output.name)
            for record in generate_transactions(seed):
                output.write(json.dumps(record, separators=(",", ":")) + "\n")
        temporary_path.replace(path)
    finally:
        if temporary_path is not None:
            temporary_path.unlink(missing_ok=True)


def main() -> None:
    parser = argparse.ArgumentParser(description="Generate labeled synthetic transactions.")
    parser.add_argument("--seed", type=int, default=DEFAULT_SEED)
    parser.add_argument("--output", type=Path, default=DEFAULT_OUTPUT)
    args = parser.parse_args()
    if not 0 <= args.seed < 2**32:
        parser.error("--seed must be an unsigned 32-bit integer")

    write_dataset(args.output, args.seed)
    total = sum(size for _, size in SPLIT_SIZES)
    print(f"Wrote {total:,} synthetic transactions to {args.output}")


if __name__ == "__main__":
    main()
