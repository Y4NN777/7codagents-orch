# Profiles

Runtime profiles for hosts and environments: allowed environment keys, read and write roots, network posture, deadlines and budget reservations. A profile is a claim about controls; state which controls are enforced, advisory or unsupported.

External provider profiles also declare provider identity/version, permitted A/B modes and capabilities, project/session scope, environment allocation, resource limits, allowed destinations, host-access policy and artifact transfer rules. A missing mandatory control refuses execution; disabling the provider must not disable unrelated native operations. Credentials are referenced, never embedded.

**Status:** reserved. No runtime profile is implemented at P0.2. The first real host and provider conformance experiments establish usable profiles and evidence.

Not here: secrets. Profiles reference an external secret source, never inline credentials.
