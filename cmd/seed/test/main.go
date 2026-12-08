package main

// import (
// 	"crypto/rand"
// 	"fmt"
// 	"log"
// 	"math/big"
// )

// func main() {
// 	var OTP int32
// 	n, err := rand.Int(rand.Reader, big.NewInt(1000000))
// 	if err != nil {
// 		log.Printf("[OTP generation] failed to generate the 6-digit OTP: %v", err)
// 	}
// 	fmt.Printf("Random generated OTP: %v", n)
// 	OTP = fmt.Sprintf("%06d", n.Int64())
// 	return otp, nil}
// 
