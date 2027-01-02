package mcpoauth

import (
	"time"

	"golang.org/x/oauth2"
)

type TokenPayload struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token,omitempty"`
	TokenType    string    `json:"token_type,omitempty"`
	Expiry       time.Time `json:"expiry,omitempty"`
	Scopes       []string  `json:"scopes,omitempty"`
}

func tokenPayloadFromOAuth(tok *oauth2.Token, fallbackScopes []string) TokenPayload {
	return TokenPayload{
		AccessToken:  tok.AccessToken,
		RefreshToken: tok.RefreshToken,
		TokenType:    tok.TokenType,
		Expiry:       tok.Expiry,
		Scopes:       uniqueStrings(fallbackScopes),
	}
}
