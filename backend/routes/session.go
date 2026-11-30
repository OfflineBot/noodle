package routes

import "encoding/hex"

func sessionToken(passwordHash [32]byte) string { return hex.EncodeToString(passwordHash[:]) }
