# Sorting algorithms

Merge sort splits the array in half, sorts each half, and merges the results. It always takes O(n log n) time and is stable, keeping equal items in their original order.

Quicksort picks a pivot and partitions the array around it. It is usually faster in practice, but a bad pivot choice makes it O(n²), so real implementations pick the pivot carefully.

Python's sorted uses Timsort, a hybrid of merge sort and insertion sort that is very fast on data that is already partly sorted.
