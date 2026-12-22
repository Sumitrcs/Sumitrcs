; define, lambda, closures, higher-order functions
(define x 10)
x
(define (square n) (* n n))
(square 12)
((lambda (a b) (+ a b)) 3 4)
(define (make-counter)
  (let ((count 0))
    (lambda () (set! count (+ count 1)) count)))
(define c1 (make-counter))
(define c2 (make-counter))
(c1)
(c1)
(c2)
(c1)
(define (compose f g) (lambda (x) (f (g x))))
((compose square (lambda (n) (+ n 1))) 4)
(map square '(1 2 3 4))
(filter even? (iota 10))
(foldl + 0 (iota 101))
(foldr cons '() '(1 2 3))
(apply + '(1 2 3 4))
(apply max (list 4 8 2))
(define (sum . nums) (foldl + 0 nums))
(sum)
(sum 1 2 3)
(define (head-and-rest first . rest) (list first rest))
(head-and-rest 1 2 3)
; let, begin, cond
(let ((a 2) (b 3)) (* a b))
(let ((x 1)) (let ((x 2) (y x)) (list x y)))
(begin 1 2 3)
(define (sign n) (cond ((< n 0) 'negative) ((= n 0) 'zero) (else 'positive)))
(map sign '(-5 0 5))
(cond (#f 1))
; recursion
(define (fact n) (if (= n 0) 1 (* n (fact (- n 1)))))
(fact 20)
(define (fib n) (if (< n 2) n (+ (fib (- n 1)) (fib (- n 2)))))
(fib 20)
; internal defines are local
(define (outer) (define (helper) 'inner) (helper))
(outer)
; mutation of pairs
(define p (list 1 2 3))
(set-car! p 'one)
(set-cdr! (cdr p) '(three))
p
; procedures are values
(procedure? car)
(procedure? square)
car
square
