// C++ sample: a namespaced class template and a small main().
#include <iostream>
#include <string>
#include <vector>

namespace trich {

template <typename T>
class Stack {
 public:
  void push(const T &value) { items_.push_back(value); }
  bool empty() const { return items_.empty(); }
  T pop() {
    T value = items_.back();
    items_.pop_back();
    return value;
  }

 private:
  std::vector<T> items_;
};

}  // namespace trich

int main() {
  trich::Stack<std::string> stack;
  stack.push("samples");
  stack.push("trich");
  while (!stack.empty())
    std::cout << stack.pop() << "\n";
  return 0;
}
