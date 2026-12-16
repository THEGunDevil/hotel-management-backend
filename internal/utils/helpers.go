package utils

import (
	"crypto/rand"
	"fmt"
	"log"
	"math/big"
)

func GenerateOTP() (string, error) {
	var OTP string
	n, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		log.Printf("[OTP generation] failed to generate the 6-digit OTP: %v", err)
	}
	OTP = fmt.Sprintf("%06d", n.Int64())
	return OTP, nil
}

