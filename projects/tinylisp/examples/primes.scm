; The sieve of Eratosthenes, with plain lists.
(define (range from to)
  (define (loop n acc) (if (< n from) acc (loop (- n 1) (cons n acc))))
  (loop (- to 1) '()))

(define (sieve numbers)
  (if (null? numbers)
      '()
      (let ((p (car numbers)))
        (cons p (sieve (filter (lambda (n) (not (= 0 (remainder n p)))) (cdr numbers)))))))

(display "Primes below 50: ")
(display (sieve (range 2 50)))
(newline)

; Closures: a bank account that remembers its balance.
(define (make-account balance)
  (lambda (amount)
    (if (> (+ balance amount) -1)
        (begin (set! balance (+ balance amount)) balance)
        "insufficient funds")))
(define account (make-account 100))
(display (list (account 50) (account -30) (account -500)))
(newline)
