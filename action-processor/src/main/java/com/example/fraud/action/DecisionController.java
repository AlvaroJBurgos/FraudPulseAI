package com.example.fraud.action;

import java.util.List;

import org.springframework.http.HttpStatus;
import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.PathVariable;
import org.springframework.web.bind.annotation.PostMapping;
import org.springframework.web.bind.annotation.RequestBody;
import org.springframework.web.bind.annotation.RequestMapping;
import org.springframework.web.bind.annotation.RestController;
import org.springframework.web.server.ResponseStatusException;

@RestController
@RequestMapping("/decisions")
class DecisionController {
    private final DecisionStore decisions;

    DecisionController(DecisionStore decisions) {
        this.decisions = decisions;
    }

    @PostMapping
    Decision record(@RequestBody Proposal proposal) {
        if (proposal.transaction() == null || proposal.decision() == null) {
            throw new ResponseStatusException(HttpStatus.BAD_REQUEST, "Expected transaction and decision");
        }

        String id = proposal.transaction().transactionId();
        if (id == null || !id.equals(proposal.decision().transactionId()) || proposal.decision().outcome() == null) {
            throw new ResponseStatusException(HttpStatus.BAD_REQUEST, "Invalid decision proposal");
        }

        Proposal saved = decisions.saveOnce(proposal);
        if (!saved.transaction().equals(proposal.transaction())) {
            throw new ResponseStatusException(HttpStatus.CONFLICT, "Transaction ID already used");
        }
        return saved.decision();
    }

    @GetMapping("/{transactionId}")
    Decision find(@PathVariable("transactionId") String transactionId) {
        return findProposal(transactionId).decision();
    }

    @GetMapping("/{transactionId}/review")
    Proposal review(@PathVariable("transactionId") String transactionId) {
        return findProposal(transactionId);
    }

    private Proposal findProposal(String transactionId) {
        return decisions.find(transactionId)
                .orElseThrow(() -> new ResponseStatusException(HttpStatus.NOT_FOUND, "Decision not found"));
    }

    record Transaction(String transactionId, long amountCents, String billingCountry,
                       String purchaseCountry, Boolean newDevice) {}

    enum Outcome { APPROVE, BLOCK }

    record Decision(String transactionId, Outcome outcome, int riskScore, List<String> reasons) {}

    record ModelScore(double probability, Double threshold) {}

    record Proposal(Transaction transaction, Decision decision, ModelScore modelScore) {}
}
