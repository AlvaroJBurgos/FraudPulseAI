import argparse
import json
import os
import re
from decimal import Decimal
from urllib.error import HTTPError
from urllib.request import Request, urlopen

from langchain_core.prompts import ChatPromptTemplate
from langchain_openai import ChatOpenAI
from langsmith import tracing_context
from openai import OpenAIError
from pydantic import BaseModel, Field


class AnalystReview(BaseModel):
    checks: list[str] = Field(min_length=1, max_length=2, description="Neutral questions the analyst can ask the customer.")


def find_model(model_url: str, api_key: str) -> str:
    request = Request(f"{model_url}/models", headers={"Authorization": f"Bearer {api_key}"})
    with urlopen(request, timeout=5) as response:
        model_ids = [model["id"] for model in json.load(response)["data"]]
    if len(model_ids) == 1:
        return model_ids[0]
    if not model_ids:
        raise ValueError("Load a chat model in LM Studio or Ollama first.")
    raise ValueError(f"Select a chat model with --model. The server lists {', '.join(model_ids)}.")


def suggest_checks(facts: dict, model: ChatOpenAI) -> AnalystReview:
    prompt = ChatPromptTemplate.from_messages([
        (
            "system",
            "Use these recorded fields to suggest one or two short questions the analyst can ask the customer. "
            "Ask whether the customer recognizes the purchase attempt or the device used. "
            "Treat the country fields as recorded billing and purchase values. "
            "Keep each question neutral and use only the supplied facts.",
        ),
        ("human", "{facts}"),
    ])
    chain = prompt | model.with_structured_output(AnalystReview, method="json_schema")
    with tracing_context(enabled=False):
        return chain.invoke({"facts": json.dumps(facts)})


def main() -> None:
    parser = argparse.ArgumentParser(description="Review a transaction already recorded by Spring Boot.")
    parser.add_argument("transaction_id")
    parser.add_argument(
        "--decisions-url",
        default=os.environ.get("ACTION_DECISIONS_URL", "http://127.0.0.1:8081/decisions"),
    )
    parser.add_argument(
        "--model-url",
        default=os.environ.get("FRAUD_REVIEW_MODEL_URL", "http://127.0.0.1:1234/v1"),
        help="OpenAI-compatible base URL for LM Studio or Ollama",
    )
    parser.add_argument("--model", default=os.environ.get("FRAUD_REVIEW_MODEL"), help="Chat model ID")
    args = parser.parse_args()
    if not re.fullmatch(r"[A-Za-z0-9_-]{1,64}", args.transaction_id):
        parser.error("Invalid transaction ID")
    review_url = f"{args.decisions_url.rstrip('/')}/{args.transaction_id}/review"
    try:
        with urlopen(review_url, timeout=5) as response:
            case = json.load(response)
    except HTTPError as error:
        if error.code == 404:
            parser.exit(1, f"Transaction {args.transaction_id} was not found in Spring Boot.\n")
        parser.exit(1, f"Spring Boot returned HTTP {error.code} while loading the transaction.\n")
    except (OSError, ValueError) as error:
        parser.exit(1, f"Could not load the transaction from Spring Boot. {error}\n")

    try:
        decision = case["decision"]
        outcome = decision["outcome"]
        risk_score = decision["riskScore"]
        transaction = case["transaction"]
        facts = {
            "amountUSD": f"${Decimal(transaction['amountCents']) / 100:,.2f}",
            "billingCountry": transaction["billingCountry"],
            "purchaseCountry": transaction["purchaseCountry"],
            "newDevice": transaction["newDevice"],
        }
        model_score = case.get("modelScore") or {}
        probability = model_score.get("probability")
        cutoff = model_score.get("threshold")
        model_url = args.model_url.rstrip("/")
        api_key = os.environ.get("FRAUD_REVIEW_API_KEY", "local")
        model = ChatOpenAI(
            model=args.model or find_model(model_url, api_key),
            base_url=model_url,
            api_key=api_key,
            use_responses_api=False,
            temperature=0,
            max_tokens=256,
            timeout=90,
            max_retries=0,
        )
        review = suggest_checks(facts, model)
    except (OpenAIError, OSError, KeyError, TypeError, ValueError) as error:
        parser.exit(1, f"Could not generate the review using {args.model_url}. {error}\n")

    print(f"Transaction {args.transaction_id}")
    print(f"Recorded decision {outcome} with risk score {risk_score}/100.")
    if probability is not None and cutoff is not None:
        relation = "met" if probability >= cutoff else "was below"
        print(f"The model score of {probability:.2%} {relation} the saved cutoff of {cutoff:.2%}.")
    new_device = "yes" if facts["newDevice"] else "no"
    print(
        f"\nTransaction summary\nPurchase attempt for {facts['amountUSD']}. "
        f"Billing country {facts['billingCountry']}, purchase country {facts['purchaseCountry']}, "
        f"new device flag {new_device}."
    )
    print("\nSuggested checks")
    for check in review.checks:
        print(f"- {check}")


if __name__ == "__main__":
    main()
