# Security Policy — VidexPulse (vxpanel)

Security is a core priority of **VidexPulse (`vxpanel`)**. We appreciate responsible disclosure of any potential vulnerabilities.

## Supported Versions

| Version | Supported |
| :--- | :--- |
| `v1.0.x` (Latest) | :white_check_mark: Yes |
| `< v1.0.0` | :x: Please upgrade to latest |

## Reporting a Vulnerability

**Please do not report security vulnerabilities through public GitHub issues.**

Instead, please report them privately through one of the following channels:
- **Support Portal (Private Ticket):** https://www.videxpulse.com/support
- **Email:** security@videxpulse.com

Please include:
1. A clear description of the vulnerability and affected component/endpoint.
2. Steps to reproduce or a proof-of-concept.
3. The potential impact and any suggested remediation if known.

We aim to acknowledge reports within **48 hours** and provide a remediation timeline once reproduced.

## Built-In Security Architecture

VidexPulse (`vxpanel`) ships with defense-in-depth protections enabled by default:
- Mandatory TOTP 2FA and 5-attempt IP login lockout
- `HttpOnly; SameSite=Strict` session cookies + strict same-origin CORS & WebSocket origin validation
- Strict `Content-Security-Policy`, `X-Frame-Options: DENY`, `X-Content-Type-Options: nosniff`, `Permissions-Policy`, and `Strict-Transport-Security` headers
- Chrooted File Manager & chrooted `vsftpd` FTP accounts
- Automated **CrowdSec** IPS, **UFW / Firewalld** rules, SSH posture audit, and **Trivy** container CVE scanning
