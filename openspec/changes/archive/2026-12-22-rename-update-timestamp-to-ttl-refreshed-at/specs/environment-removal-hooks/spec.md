## MODIFIED Requirements

### Requirement: Removal expiry accounts for group activity

The system SHALL calculate the environment's removal expiry by adding the maximum removal TTL (using `DEFAULT_REMOVAL_TTL` for members that omit `kelm.riftonix.io/ttl.removal`) to the later of the latest namespace creation time and any present `kelm.riftonix.io/ttl.refreshed-at` (or deprecated `kelm.riftonix.io/updateTimestamp` fallback) in the environment, with or without hooks.

#### Scenario: An update extends the group lifetime

- **GIVEN** a member has a `kelm.riftonix.io/ttl.refreshed-at` (or deprecated `kelm.riftonix.io/updateTimestamp`) later than the latest creation time
- **WHEN** Kelm recalculates the timer before removal starts
- **THEN** it uses that refresh timestamp as the start of the group's removal TTL

#### Scenario: No member sets updateTimestamp

- **GIVEN** no member of the environment sets `kelm.riftonix.io/ttl.refreshed-at` or `kelm.riftonix.io/updateTimestamp`
- **WHEN** Kelm calculates the timer
- **THEN** it uses the latest namespace creation time as the start of the environment's removal TTL
