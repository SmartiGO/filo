# Testing Requirements

## Minimum Test Coverage: 80%

Test Types (ALL required):
1. **Unit Tests** - Individual functions, utilities, components
2. **Integration Tests** - API endpoints, database operations
3. **E2E Tests** - Critical user flows (framework chosen per language)

## Test-Driven Development

Preferred workflow:
1. For bug fixes, reproduce the bug first when practical
2. Add focused tests before or during implementation when they materially reduce regression risk
3. Implement the smallest fix or feature that satisfies the requirement
4. Run the relevant tests and verify the behavior
5. Refactor only if it improves clarity or maintainability
6. Verify coverage expectations for the touched area when coverage is tracked

## Troubleshooting Test Failures

1. Use `/investigate` for unclear failures or regressions
2. Check test isolation
3. Verify mocks are correct
4. Fix implementation, not tests (unless tests are wrong)

## Test Structure (AAA Pattern)

Prefer Arrange-Act-Assert structure for tests:

```typescript
test('calculates similarity correctly', () => {
  // Arrange
  const vector1 = [1, 0, 0]
  const vector2 = [0, 1, 0]

  // Act
  const similarity = calculateCosineSimilarity(vector1, vector2)

  // Assert
  expect(similarity).toBe(0)
})
```

### Test Naming

Use descriptive names that explain the behavior under test:

```typescript
test('returns empty array when no markets match query', () => {})
test('throws error when API key is missing', () => {})
test('falls back to substring search when Redis is unavailable', () => {})
```
