; errors are reported and the REPL carries on
(car '())
undefined-thing
(+ 1 "two")
(quotient 1 0)
(* 9223372036854775807 2)
(1 2 3)
((lambda (x) x))
((lambda (x) x) 1 2)
(cons 1)
(error "custom message")
(define (forever n) (+ 1 (forever n)))
(forever 1)
'still-running
(length '(1 . 2))
