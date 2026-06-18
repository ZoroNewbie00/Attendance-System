# Security Checklist & Pen Testing Guide

## 🔒 AttendSync Security Audit Checklist

### Authentication & Authorization
- [ ] Argon2id parameters match OWASP recommendations (19MiB, t=2, p=1)
- [ ] RS256 JWT with ≥2048-bit RSA keys
- [ ] Access token TTL ≤ 15 minutes
- [ ] Refresh token rotation with family-based replay detection
- [ ] Rate limiting on login: 5 attempts/minute/user
- [ ] Rate limiting on attendance mark: 3 attempts/session/student
- [ ] RBAC enforcement on all gRPC methods
- [ ] Device fingerprint binding (Layer 4)

### GPS Anti-Spoofing (8-Layer Pipeline)
- [ ] Layer 1: Haversine distance check (40m radius)
- [ ] Layer 2: GPS accuracy gating (≤30m)
- [ ] Layer 3: Velocity impossibility check (≤15 km/h implied speed)
- [ ] Layer 4: Device fingerprint binding
- [ ] Layer 5: Sliding window rate limiter
- [ ] Layer 6: One-time session token
- [ ] Layer 7: Mock location detection (static readings, round numbers)
- [ ] Layer 8: IP intelligence (VPN/proxy detection, geo-IP mismatch)

### Transport Security
- [ ] TLS 1.2+ on all connections
- [ ] HSTS with preload
- [ ] CSP headers (no unsafe-eval in production)
- [ ] X-Frame-Options: DENY
- [ ] X-Content-Type-Options: nosniff
- [ ] Referrer-Policy: strict-origin-when-cross-origin
- [ ] Permissions-Policy: geolocation=(self)

### Data Protection
- [ ] Passwords hashed with Argon2id (never stored plaintext)
- [ ] Refresh tokens stored as SHA-256 hashes
- [ ] GPS data retained per policy (pg_cron cleanup at 90 days)
- [ ] PII in logs: student IDs logged, but names/emails redacted
- [ ] Database connections use SSL (verify-full in production)
- [ ] Redis connections use TLS in production

### Infrastructure
- [ ] Pods run as non-root (UID 65534)
- [ ] Read-only root filesystem
- [ ] No privilege escalation
- [ ] NetworkPolicy restricts pod-to-pod communication
- [ ] Secrets managed via K8s secrets (not env vars in Dockerfiles)
- [ ] Docker images use multi-stage builds (no build tools in runtime)
- [ ] Health check endpoints don't leak internal state

### Pen Testing Scenarios

#### Scenario 1: GPS Spoofing
```bash
# Test with exact same coordinates repeated (should flag MOCK_LOCATION_SUSPECTED)
for i in {1..5}; do
  curl -X POST http://localhost:8081/api/attendance/mark \
    -H "Authorization: Bearer $TOKEN" \
    -d '{"session_token":"'$SESSION_TOKEN'","latitude":18.520400,"longitude":73.856700,"accuracy":5.0}'
done
```

#### Scenario 2: Token Replay Attack
```bash
# Use a revoked refresh token (should trigger family revocation)
curl -X POST http://localhost:8081/api/auth/refresh \
  -d '{"refresh_token":"PREVIOUSLY_USED_TOKEN"}'
# Expected: 401 + "Security alert: your session has been compromised"
```

#### Scenario 3: Rate Limit Bypass
```bash
# Attempt > 3 marks on the same session
for i in {1..5}; do
  curl -X POST http://localhost:8081/api/attendance/mark \
    -H "Authorization: Bearer $TOKEN" \
    -d '{"session_token":"'$SESSION_TOKEN'","latitude":'$(echo "18.5204 + 0.000$i" | bc)',"longitude":73.8567,"accuracy":5.0}'
done
# Expected: 4th and 5th requests return RATE_LIMIT_EXCEEDED
```

#### Scenario 4: Expired Session Token
```bash
# Wait for session to expire, then try to mark
sleep 310  # 5 min + 10s
curl -X POST http://localhost:8081/api/attendance/mark \
  -H "Authorization: Bearer $TOKEN" \
  -d '{"session_token":"'$EXPIRED_TOKEN'",...}'
# Expected: 404 "session not found or has expired"
```

#### Scenario 5: Cross-Course Marking
```bash
# Student enrolled in CS301 tries to mark for CS302 session
# Expected: 403 "you are not enrolled in this course"
```

#### Scenario 6: VPN/Proxy Detection
```bash
# Mark from a known VPN IP
curl -X POST http://localhost:8081/api/attendance/mark \
  -H "Authorization: Bearer $TOKEN" \
  -H "X-Forwarded-For: 104.28.1.1" \
  -d '{...}'
# Expected: FLAGGED or REJECTED with VPN_DETECTED
```
