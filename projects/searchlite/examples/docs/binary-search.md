# Binary search

Binary search finds an item in a sorted array by halving the range each step. Compare with the middle element: if the target is smaller, search the left half, otherwise the right half. A million sorted items need at most twenty comparisons.

The classic bug is in the middle calculation. Writing (low + high) / 2 can overflow in languages with fixed-size integers, so careful code writes low + (high - low) / 2.

Binary search only works on sorted data. Sorting first costs O(n log n), which pays off when you search the same data many times.
