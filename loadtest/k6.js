import { check } from 'k6';
import exec from 'k6/execution';
import http from 'k6/http';

const fraudUrl = __ENV.FRAUD_URL || 'http://127.0.0.1:8080';

export const options = {
  scenarios: {
    transactions: {
      executor: 'constant-arrival-rate',
      duration: '1m',
      rate: 1000,
      timeUnit: '1m',
      preAllocatedVUs: 20,
      maxVUs: 100,
    },
  },
  thresholds: {
    http_req_duration: ['p(99)<200'],
    http_req_failed: ['rate<0.001'],
    checks: ['rate==1'],
    dropped_iterations: ['count==0'],
  },
};

export function setup() {
  return { runId: Date.now() };
}

export default function ({ runId }) {
  const iteration = exec.scenario.iterationInTest;
  const suspicious = iteration % 10 === 0;
  const transaction = {
    transactionId: 'load-' + runId + '-' + iteration,
    amountCents: suspicious ? 150000 : 2500,
    billingCountry: 'ES',
    purchaseCountry: suspicious ? 'US' : 'ES',
    newDevice: suspicious,
  };
  const response = http.post(fraudUrl + '/transactions', JSON.stringify(transaction), {
    headers: { 'Content-Type': 'application/json' },
  });
  check(response, {
    'expected decision returned': (result) =>
      result.status === 200 && result.json('outcome') === (suspicious ? 'BLOCK' : 'APPROVE'),
  });
}
