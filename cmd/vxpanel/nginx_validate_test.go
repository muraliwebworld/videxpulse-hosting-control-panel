package main

import "testing"

func TestValidateCustomNginxDirectives(t *testing.T) {
	blocked := []struct {
		name  string
		input string
	}{
		{"one-line alias", `location /x { alias /etc; }`},
		{"one-line root", `location /x { root /etc; }`},
		{"one-line fastcgi_pass", `location /x { fastcgi_pass unix:/run/php.sock; }`},
		{"one-line access_log", `location /x { access_log /var/www/html/o.log; }`},
		{"multi-stmt add_header + root", `add_header X "a"; root /etc;`},
		{"multi-stmt set + root", `set $a b; root /etc;`},
		{"multi-stmt rewrite + root", `rewrite ^ /x break; root /etc;`},
		{"one-line proxy_pass metadata", `location /m { proxy_pass http://169.254.169.254/; }`},
		{"proxy_pass variable ssrf", "set $u http://169.254.169.254/;\nlocation /m { proxy_pass $u; }"},
		{"try_files traversal", `try_files $uri /../../etc/passwd;`},
		{"multi-line alias", "location /x {\n  alias /etc;\n}"},
		{"multi-line proxy_pass metadata", "location /x {\n  proxy_pass http://169.254.169.254/;\n}"},
		{"unterminated quote", `add_header X "unterminated;`},
	}
	for _, tc := range blocked {
		if err := validateCustomNginxDirectives(tc.input); err == nil {
			t.Errorf("%s: expected error, got nil for %q", tc.name, tc.input)
		}
	}

	allowed := []struct {
		name  string
		input string
	}{
		{"empty", ""},
		{"one-line if return", `if ($arg_x) { return 200; }`},
		{"csp with semicolons in quotes", `add_header Content-Security-Policy "default-src 'self'; base-uri 'self'; object-src 'none';" always;`},
		{"wordpress management subpath", "location ^~ /management/ {\n  proxy_pass http://127.0.0.1:8081;\n  proxy_hide_header X-Frame-Options;\n  proxy_set_header Host $host;\n  add_header X-Frame-Options \"SAMEORIGIN\" always;\n}"},
		{"cors set variable", "location ^~ /management/wp-json/ {\n  set $cors_allow_origin \"\";\n  add_header Access-Control-Allow-Origin $cors_allow_origin;\n}"},
	}
	for _, tc := range allowed {
		if err := validateCustomNginxDirectives(tc.input); err != nil {
			t.Errorf("%s: expected nil, got %v for %q", tc.name, err, tc.input)
		}
	}
}
