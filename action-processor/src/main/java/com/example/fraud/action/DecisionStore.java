package com.example.fraud.action;

import java.util.Optional;

import com.example.fraud.action.DecisionController.Proposal;
import org.springframework.jdbc.core.simple.JdbcClient;
import org.springframework.stereotype.Repository;
import tools.jackson.databind.json.JsonMapper;

@Repository
class DecisionStore {
    private final JdbcClient jdbc;
    private final JsonMapper json;

    DecisionStore(JdbcClient jdbc, JsonMapper json) {
        this.jdbc = jdbc;
        this.json = json;
    }

    Proposal saveOnce(Proposal proposal) {
        String id = proposal.transaction().transactionId();
        int inserted = jdbc.sql("""
                INSERT INTO decisions (transaction_id, proposal_json)
                VALUES (:id, :proposal)
                ON CONFLICT (transaction_id) DO NOTHING
                """)
                .param("id", id)
                .param("proposal", json.writeValueAsString(proposal))
                .update();

        return inserted == 1 ? proposal : find(id).orElseThrow();
    }

    Optional<Proposal> find(String id) {
        return jdbc.sql("SELECT proposal_json FROM decisions WHERE transaction_id = :id")
                .param("id", id)
                .query(String.class)
                .optional()
                .map(payload -> json.readValue(payload, Proposal.class));
    }
}
